package main

import "sort"

// exposureWeight returns the §11 weight of an open exposure on day d.
func (st *State) exposureWeight(ex *Exposure, dep *Deployment, adv *Advisory, day int) int64 {
	w := int64(dep.Criticality) * int64(adv.Severity)
	if adv.ExploitedDay != nil && *adv.ExploitedDay <= day {
		w *= 10
	}
	if day > ex.FixBy {
		w *= 5
	}
	return w
}

// priorityRampDays is how many days before fix_by the planner starts ramping
// up an exposure's priority toward the overdue multiplier: one maintenance
// week, so an exposure about to cross fix_by on the next window is preferred.
const priorityRampDays = 7

// exploitationCoefficient weights an advisory's per-mille likelihood in the
// planner's priority. A fully certain future exploitation multiplies loss by
// 10x; because the service replans every day and can still close an exposure
// on a later day, the heuristic uses a tempered coefficient (4 instead of 9)
// measured on sample quarters, while still preferring higher-likelihood risk.
const exploitationCoefficient = 4

// exposurePriority estimates the loss an open exposure is likely to cause if
// left open. Unlike exposureWeight (the §11 accounting weight for one day), it
// weighs exploitation likelihood for advisories not yet exploited and ramps
// toward the 5x overdue multiplier as fix_by approaches. It is only a planner
// heuristic; plan validity and /summary do not depend on it.
func (st *State) exposurePriority(ex *Exposure, dep *Deployment, adv *Advisory, day int) int64 {
	base := int64(dep.Criticality) * int64(adv.Severity)
	if base == 0 {
		return 0
	}
	// Exploitation multiplier, scaled by 1000: an exploited advisory is a
	// certain 10x; an unexploited one with per-mille likelihood l gets
	// 1000 + exploitationCoefficient*l, so higher likelihood ranks ahead.
	var exploit int64
	if adv.ExploitedDay != nil && *adv.ExploitedDay <= day {
		exploit = 10000
	} else {
		lik := adv.Likelihood
		if lik < 0 {
			lik = 0
		} else if lik > 1000 {
			lik = 1000
		}
		exploit = 1000 + exploitationCoefficient*int64(lik)
	}
	// Overdue multiplier, scaled by 1000, with a linear ramp over the final
	// priorityRampDays days before fix_by.
	var due int64
	if day > ex.FixBy {
		due = 5000
	} else if daysLeft := ex.FixBy - day; daysLeft < priorityRampDays {
		due = 1000 + 4000*int64(priorityRampDays-daysLeft)/int64(priorityRampDays)
	} else {
		due = 1000
	}
	return base * exploit / 1000 * due / 1000
}

type releaseEntry struct {
	s string
	v version
}

type pairKey struct {
	depID string
	pkg   string
}

type pairExposure struct {
	adv    *Advisory
	ranges []parsedRange
	w      int64
}

type pairGroup struct {
	depID   string
	pkg     string
	running version
	exps    []pairExposure
}

func mergeIntervals(intervals [][2]int) [][2]int {
	if len(intervals) < 2 {
		return intervals
	}
	sort.Slice(intervals, func(i, j int) bool {
		if intervals[i][0] != intervals[j][0] {
			return intervals[i][0] < intervals[j][0]
		}
		return intervals[i][1] < intervals[j][1]
	})
	out := intervals[:1]
	for _, iv := range intervals[1:] {
		last := &out[len(out)-1]
		if iv[0] <= last[1] {
			if iv[1] > last[1] {
				last[1] = iv[1]
			}
		} else {
			out = append(out, iv)
		}
	}
	return out
}

// bestTarget picks the released version newer than running that closes the
// greatest total priority weight of the pair's open exposures. Ties prefer
// closing more exposures, then the oldest version. It reports whether any
// released version closes at least one open exposure.
func bestTarget(rels []releaseEntry, start int, exps []pairExposure) (idx int, closedWeight int64, closed int, ok bool) {
	n := len(rels) - start
	if n <= 0 {
		return 0, 0, 0, false
	}
	diffW := make([]int64, n+1)
	diffC := make([]int32, n+1)
	baseW := int64(0)
	baseC := 0
	var intervals [][2]int
	for _, pe := range exps {
		baseW += pe.w
		baseC++
		// A range covers a contiguous span of the sorted release list.
		// Everything outside the union of an advisory's ranges closes it.
		intervals = intervals[:0]
		for _, r := range pe.ranges {
			lo := start
			if r.hasIntro {
				at := sort.Search(len(rels), func(i int) bool {
					return compareParsed(rels[i].v, r.intro) >= 0
				})
				if at > lo {
					lo = at
				}
			}
			hi := len(rels)
			if r.hasFixed {
				at := sort.Search(len(rels), func(i int) bool {
					return compareParsed(rels[i].v, r.fixed) >= 0
				})
				if at < hi {
					hi = at
				}
			}
			if lo < start {
				lo = start
			}
			if lo < hi {
				intervals = append(intervals, [2]int{lo - start, hi - start})
			}
		}
		for _, iv := range mergeIntervals(intervals) {
			diffW[iv[0]] -= pe.w
			diffW[iv[1]] += pe.w
			diffC[iv[0]]--
			diffC[iv[1]]++
		}
	}
	bestW := int64(-1)
	bestC := -1
	bestIdx := -1
	curW, curC := baseW, baseC
	for i := 0; i < n; i++ {
		curW += diffW[i]
		curC += int(diffC[i])
		if curC <= 0 {
			continue
		}
		if curW > bestW || (curW == bestW && curC > bestC) {
			bestW, bestC, bestIdx = curW, curC, start+i
		}
	}
	if bestIdx < 0 {
		return 0, 0, 0, false
	}
	return bestIdx, bestW, bestC, true
}

// computePlan implements the improved planner experiment. For each
// (deployment, package) whose deployment window includes day, it chooses the
// target version that closes the greatest total open-exposure weight across
// all advisories on that pair (not just the single top-ranked advisory), then
// ranks (deployment, package) candidates by total weight closed. Exposure
// weight for ranking is exposurePriority, which accounts for exploitation
// likelihood and approaching/overdue fix_by days. The result obeys §1 rules 3
// and 4, uses at most one upgrade per (deployment, package), and is
// deterministic.
func (st *State) computePlan(day, slots int) []Upgrade {
	upgrades := make([]Upgrade, 0)
	if slots <= 0 {
		return upgrades
	}

	releaseLists := make(map[string][]releaseEntry)
	getReleases := func(pkg string) []releaseEntry {
		if list, ok := releaseLists[pkg]; ok {
			return list
		}
		vers := st.releases[pkg]
		list := make([]releaseEntry, 0, len(vers))
		for s := range vers {
			list = append(list, releaseEntry{s: s, v: parseVersion(s)})
		}
		sort.Slice(list, func(i, j int) bool {
			return compareParsed(list[i].v, list[j].v) < 0
		})
		releaseLists[pkg] = list
		return list
	}

	rangeCache := make(map[*Advisory][]parsedRange)
	groups := make(map[pairKey]*pairGroup)
	for _, e := range st.sortedExposureEntries() {
		ex, dep, adv := e.ex, e.dep, e.adv
		if dep == nil || adv == nil || !windowIncludes(dep.Windows, day) {
			continue
		}
		key := pairKey{ex.DeploymentID, ex.Package}
		g := groups[key]
		if g == nil {
			g = &pairGroup{depID: ex.DeploymentID, pkg: ex.Package, running: e.ver}
			groups[key] = g
		}
		ranges, ok := rangeCache[adv]
		if !ok {
			ranges = parseAdvisoryRanges(adv)
			rangeCache[adv] = ranges
		}
		g.exps = append(g.exps, pairExposure{
			adv:    adv,
			ranges: ranges,
			w:      st.exposurePriority(ex, dep, adv, day),
		})
	}

	type candidate struct {
		depID string
		pkg   string
		tgt   string
		w     int64
	}
	cands := make([]candidate, 0, len(groups))
	for _, g := range groups {
		rels := getReleases(g.pkg)
		if len(rels) == 0 {
			continue
		}
		start := sort.Search(len(rels), func(i int) bool {
			return compareParsed(rels[i].v, g.running) > 0
		})
		idx, w, closed, ok := bestTarget(rels, start, g.exps)
		if !ok {
			continue
		}
		// One slot is more valuable when it clears every advisory on the
		// pair instead of leaving another advisory open for a later plan.
		// Scale by (open + closed) / open: up to a 2x bonus for a full clear.
		if total := len(g.exps); total > 0 && closed > 0 {
			w = w * int64(total+closed) / int64(total)
		}
		cands = append(cands, candidate{depID: g.depID, pkg: g.pkg, tgt: rels[idx].s, w: w})
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].w != cands[j].w {
			return cands[i].w > cands[j].w
		}
		if cands[i].depID != cands[j].depID {
			return cands[i].depID < cands[j].depID
		}
		return cands[i].pkg < cands[j].pkg
	})

	for _, c := range cands {
		if len(upgrades) >= slots {
			break
		}
		upgrades = append(upgrades, Upgrade{
			DeploymentID: c.depID,
			Package:      c.pkg,
			Version:      c.tgt,
		})
	}
	return upgrades
}

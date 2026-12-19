package main

import "sort"

// exposureWeight returns the weight of an open exposure on day d (§11).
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

type releaseEntry struct {
	s string
	v version
}

// computePlan implements the §14 starting policy: rank closable exposures by
// weight (descending), then deployment_id, then advisory_id, and fill slots,
// at most one upgrade per deployment and package.
//
// Only the best-ranked exposure for each (deployment, package) can ever be
// selected, since later ones for the same pair are skipped by the policy. We
// reduce to those candidates first to keep planning fast at full volume.
func (st *State) computePlan(day, slots int) []Upgrade {
	upgrades := make([]Upgrade, 0)
	if slots <= 0 {
		return upgrades
	}

	releaseLists := make(map[string][]releaseEntry, len(st.releases))
	for pkg, vers := range st.releases {
		list := make([]releaseEntry, 0, len(vers))
		for s := range vers {
			list = append(list, releaseEntry{s: s, v: parseVersion(s)})
		}
		sort.Slice(list, func(i, j int) bool {
			return compareParsed(list[i].v, list[j].v) < 0
		})
		releaseLists[pkg] = list
	}

	safeLists := map[*Advisory][]releaseEntry{}
	safeVersions := func(adv *Advisory) []releaseEntry {
		if list, ok := safeLists[adv]; ok {
			return list
		}
		rels := releaseLists[adv.Package]
		ranges := parseAdvisoryRanges(adv)
		list := make([]releaseEntry, 0, len(rels))
		for _, re := range rels {
			if !inParsedRanges(ranges, re.v) {
				list = append(list, re)
			}
		}
		safeLists[adv] = list
		return list
	}

	type candidate struct {
		depID string
		advID string
		pkg   string
		tgt   string
		w     int64
	}
	type groupKey struct {
		depID string
		pkg   string
	}
	best := make(map[groupKey]candidate)

	for _, e := range st.sortedExposureEntries() {
		ex, dep, adv := e.ex, e.dep, e.adv
		if dep == nil || adv == nil || !windowIncludes(dep.Windows, day) {
			continue
		}
		safe := safeVersions(adv)
		idx := sort.Search(len(safe), func(i int) bool {
			return compareParsed(safe[i].v, e.ver) > 0
		})
		if idx == len(safe) {
			continue
		}
		cand := candidate{
			depID: ex.DeploymentID,
			advID: ex.AdvisoryID,
			pkg:   ex.Package,
			tgt:   safe[idx].s,
			w:     st.exposureWeight(ex, dep, adv, day),
		}
		key := groupKey{cand.depID, cand.pkg}
		if prev, ok := best[key]; !ok || cand.w > prev.w || (cand.w == prev.w && cand.advID < prev.advID) {
			best[key] = cand
		}
	}

	cands := make([]candidate, 0, len(best))
	for _, c := range best {
		cands = append(cands, c)
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].w != cands[j].w {
			return cands[i].w > cands[j].w
		}
		if cands[i].depID != cands[j].depID {
			return cands[i].depID < cands[j].depID
		}
		return cands[i].advID < cands[j].advID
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

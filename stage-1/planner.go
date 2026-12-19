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

// oldestClosingVersion returns the oldest released version of pkg that is newer
// than cur and lies outside every range of adv. ok is false when none exists.
func (st *State) oldestClosingVersion(pkg, cur string, adv *Advisory) (string, bool) {
	vers := st.releases[pkg]
	best := ""
	for v := range vers {
		if compareVersions(v, cur) <= 0 {
			continue
		}
		if adv.containsVersion(v) {
			continue
		}
		if best == "" || compareVersions(v, best) < 0 {
			best = v
		}
	}
	return best, best != ""
}

// computePlan implements the §14 starting policy: rank closable exposures by
// weight (descending), then deployment_id, then advisory_id, and fill slots,
// at most one upgrade per deployment and package.
func (st *State) computePlan(day, slots int) []Upgrade {
	type candidate struct {
		ex  *Exposure
		w   int64
		tgt string
	}
	cands := make([]candidate, 0)
	for _, ex := range st.exposures {
		dep := st.deployments[ex.DeploymentID]
		adv := st.advisories[ex.AdvisoryID]
		if !windowIncludes(dep.Windows, day) {
			continue
		}
		tgt, ok := st.oldestClosingVersion(ex.Package, ex.Version, adv)
		if !ok {
			continue
		}
		cands = append(cands, candidate{ex, st.exposureWeight(ex, dep, adv, day), tgt})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].w != cands[j].w {
			return cands[i].w > cands[j].w
		}
		if cands[i].ex.DeploymentID != cands[j].ex.DeploymentID {
			return cands[i].ex.DeploymentID < cands[j].ex.DeploymentID
		}
		return cands[i].ex.AdvisoryID < cands[j].ex.AdvisoryID
	})

	upgrades := make([]Upgrade, 0)
	used := map[string]bool{}
	for _, c := range cands {
		if len(upgrades) >= slots {
			break
		}
		ukey := c.ex.DeploymentID + "\x00" + c.ex.Package
		if used[ukey] {
			continue
		}
		upgrades = append(upgrades, Upgrade{
			DeploymentID: c.ex.DeploymentID,
			Package:      c.ex.Package,
			Version:      c.tgt,
		})
		used[ukey] = true
	}
	return upgrades
}

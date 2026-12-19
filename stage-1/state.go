package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

const logFileName = "log.jsonl"

// State holds all mutable service state, guarded by mu. It is rebuilt from an
// append-only JSON-lines log on startup.
type State struct {
	mu sync.Mutex

	dataDir string
	logFile *os.File

	teams        map[string]string // team_id -> current token
	feedToken    string
	scannerToken string
	opsToken     string
	tokensHeld   map[string]bool // every token ever held

	deployments map[string]*Deployment
	releases    map[string]map[string]int // package -> version -> day
	advisories  map[string]*Advisory
	exposures   map[string]*Exposure // deploymentID \x00 advisoryID
	plans       map[int]*Plan

	idempotency map[string]*idempotencyRecord // caller \x00 key

	highestDay int
}

func NewState(dataDir string) (*State, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	st := &State{
		dataDir:     dataDir,
		teams:       map[string]string{},
		tokensHeld:  map[string]bool{},
		deployments: map[string]*Deployment{},
		releases:    map[string]map[string]int{},
		advisories:  map[string]*Advisory{},
		exposures:   map[string]*Exposure{},
		plans:       map[int]*Plan{},
		idempotency: map[string]*idempotencyRecord{},
	}
	f, err := os.OpenFile(filepath.Join(dataDir, logFileName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	st.logFile = f
	if err := st.replay(); err != nil {
		f.Close()
		return nil, err
	}
	return st, nil
}

func (st *State) replay() error {
	f, err := os.Open(filepath.Join(st.dataDir, logFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var goodOffset int64
	var truncated bool
	for sc.Scan() {
		line := sc.Bytes()
		lineLen := int64(len(line)) + 1
		if len(bytes.TrimSpace(line)) == 0 {
			goodOffset += lineLen
			continue
		}
		var rec logRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			truncated = true
			break
		}
		if err := st.applyLogRecord(rec); err != nil {
			return err
		}
		goodOffset += lineLen
	}
	if err := sc.Err(); err != nil && !truncated {
		// A trailing line too long for the scanner buffer is treated like a
		// partial write and discarded below.
		truncated = true
	}
	if truncated {
		// A crash mid-append can leave a partial trailing record. Only complete
		// records (which were fsynced before answering) are replayed.
		f.Close()
		wf, err := os.OpenFile(filepath.Join(st.dataDir, logFileName), os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if err := wf.Truncate(goodOffset); err != nil {
			wf.Close()
			return err
		}
		if err := wf.Sync(); err != nil {
			wf.Close()
			return err
		}
		return wf.Close()
	}
	// Ensure the log ends with a newline even if a prior crash stopped right
	// after a complete JSON line.
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], fi.Size()-1); err == nil && last[0] != '\n' {
			f.Close()
			wf, err := os.OpenFile(filepath.Join(st.dataDir, logFileName), os.O_WRONLY|os.O_APPEND, 0o644)
			if err != nil {
				return err
			}
			if _, err := wf.Write([]byte{'\n'}); err != nil {
				wf.Close()
				return err
			}
			if err := wf.Sync(); err != nil {
				wf.Close()
				return err
			}
			return wf.Close()
		}
	}
	return nil
}

func (st *State) applyLogRecord(rec logRecord) error {
	switch rec.Type {
	case "snapshot":
		var s snapshotContent
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		st.loadSnapshot(&s)
	case "release":
		var s releaseSnapshot
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		st.applyRelease(s.Package, s.Version, s.Day)
	case "advisory":
		var a Advisory
		if err := json.Unmarshal(rec.Data, &a); err != nil {
			return err
		}
		st.applyAdvisory(&a)
	case "exploited":
		var s exploitedSnapshot
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		st.applyExploited(s.AdvisoryID, s.Day)
	case "scan":
		var s scanSnapshot
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		st.applyScan(s.DeploymentID, s.Day, s.Packages)
	case "change":
		var s changeSnapshot
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		st.applyChange(s.DeploymentID, s.Day, s.Criticality, s.Windows)
	case "token":
		var s tokenSnapshot
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		st.applyToken(s.Kind, s.TeamID, s.Token, s.Day)
	case "plan":
		var s planSnapshot
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		st.applyPlan(s.Day, s.Slots, s.Upgrades)
	case "idem":
		var r idempotencyRecord
		if err := json.Unmarshal(rec.Data, &r); err != nil {
			return err
		}
		st.idempotency[r.Caller+"\x00"+r.Key] = &r
	default:
		return fmt.Errorf("replay: unknown log record type %q", rec.Type)
	}
	return nil
}

// appendRecords writes all records to the log and fsyncs once.
func (st *State) appendRecords(recs []logRecord) error {
	for _, r := range recs {
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err := st.logFile.Write(line); err != nil {
			return err
		}
		if _, err := st.logFile.Write([]byte{'\n'}); err != nil {
			return err
		}
	}
	return st.logFile.Sync()
}

func logRecordOf(typeName string, data interface{}) logRecord {
	return logRecord{Type: typeName, Data: mustJSON(data)}
}

// ---- state mutations (also used by replay) ----

func (st *State) applyRelease(pkg, ver string, day int) *logRecord {
	if st.releases[pkg] == nil {
		st.releases[pkg] = map[string]int{}
	}
	st.releases[pkg][ver] = day
	if day > st.highestDay {
		st.highestDay = day
	}
	rec := logRecordOf("release", releaseSnapshot{pkg, ver, day})
	return &rec
}

func (st *State) applyAdvisory(adv *Advisory) *logRecord {
	st.advisories[adv.AdvisoryID] = adv
	for depID, dep := range st.deployments {
		for _, p := range dep.Packages {
			if p.Package == adv.Package && adv.containsVersion(p.Version) {
				key := depID + "\x00" + adv.AdvisoryID
				st.exposures[key] = &Exposure{
					DeploymentID: depID,
					AdvisoryID:   adv.AdvisoryID,
					Package:      adv.Package,
					Version:      p.Version,
					OpenedDay:    adv.PublishedDay,
					FixBy:        fixBy(adv.Severity, adv.PublishedDay),
				}
				break
			}
		}
	}
	if adv.PublishedDay > st.highestDay {
		st.highestDay = adv.PublishedDay
	}
	rec := logRecordOf("advisory", adv)
	return &rec
}

func (st *State) applyExploited(advisoryID string, day int) *logRecord {
	adv := st.advisories[advisoryID]
	d := day
	adv.ExploitedDay = &d
	if day > st.highestDay {
		st.highestDay = day
	}
	rec := logRecordOf("exploited", exploitedSnapshot{advisoryID, day})
	return &rec
}

func (st *State) applyScan(deploymentID string, day int, packages []PackageVersion) *logRecord {
	dep := st.deployments[deploymentID]
	dep.Packages = packages
	d := day
	dep.LastScanDay = &d
	st.recomputeDeploymentExposures(deploymentID, day)
	if day > st.highestDay {
		st.highestDay = day
	}
	rec := logRecordOf("scan", scanSnapshot{deploymentID, day, packages})
	return &rec
}

func (st *State) applyChange(deploymentID string, day int, crit *int, windows []int) *logRecord {
	dep := st.deployments[deploymentID]
	if crit != nil {
		dep.Criticality = *crit
	}
	if windows != nil {
		dep.Windows = windows
	}
	if day > st.highestDay {
		st.highestDay = day
	}
	rec := logRecordOf("change", changeSnapshot{deploymentID, day, crit, windows})
	return &rec
}

func (st *State) applyToken(kind, teamID, token string, day int) *logRecord {
	switch kind {
	case "feed":
		st.feedToken = token
	case "scanner":
		st.scannerToken = token
	case "team":
		st.teams[teamID] = token
	}
	st.tokensHeld[token] = true
	if day > st.highestDay {
		st.highestDay = day
	}
	rec := logRecordOf("token", tokenSnapshot{kind, teamID, token, day})
	return &rec
}

func (st *State) applyPlan(day, slots int, upgrades []Upgrade) *logRecord {
	st.plans[day] = &Plan{Day: day, Slots: slots, Upgrades: upgrades}
	if day > st.highestDay {
		st.highestDay = day
	}
	rec := logRecordOf("plan", planSnapshot{day, slots, upgrades})
	return &rec
}

// recomputeDeploymentExposures re-evaluates every advisory against a
// deployment's freshly reported packages, opening, updating or closing
// exposures as needed.
func (st *State) recomputeDeploymentExposures(depID string, day int) {
	dep := st.deployments[depID]
	pv := make(map[string]string, len(dep.Packages))
	for _, p := range dep.Packages {
		pv[p.Package] = p.Version
	}
	for advID, adv := range st.advisories {
		key := depID + "\x00" + advID
		ver, runs := pv[adv.Package]
		if runs && adv.containsVersion(ver) {
			if ex, ok := st.exposures[key]; ok {
				ex.Version = ver
			} else {
				st.exposures[key] = &Exposure{
					DeploymentID: depID,
					AdvisoryID:   advID,
					Package:      adv.Package,
					Version:      ver,
					OpenedDay:    day,
					FixBy:        fixBy(adv.Severity, day),
				}
			}
		} else {
			delete(st.exposures, key)
		}
	}
}

// loadSnapshot replaces all state from a snapshot content (used by replay of a
// snapshot record and by reset/import).
func (st *State) loadSnapshot(s *snapshotContent) {
	st.teams = make(map[string]string, len(s.Teams))
	for _, t := range s.Teams {
		st.teams[t.TeamID] = t.Token
	}
	st.feedToken = s.FeedToken
	st.scannerToken = s.ScannerToken
	st.opsToken = s.OpsToken
	st.tokensHeld = make(map[string]bool, len(s.TokensHeld))
	for _, t := range s.TokensHeld {
		st.tokensHeld[t] = true
	}
	st.deployments = make(map[string]*Deployment, len(s.Deployments))
	for _, d := range s.Deployments {
		st.deployments[d.DeploymentID] = d
	}
	st.releases = make(map[string]map[string]int)
	for _, r := range s.Releases {
		if st.releases[r.Package] == nil {
			st.releases[r.Package] = map[string]int{}
		}
		st.releases[r.Package][r.Version] = r.Day
	}
	st.advisories = make(map[string]*Advisory, len(s.Advisories))
	for _, a := range s.Advisories {
		st.advisories[a.AdvisoryID] = a
	}
	st.exposures = make(map[string]*Exposure, len(s.Exposures))
	for _, e := range s.Exposures {
		st.exposures[e.DeploymentID+"\x00"+e.AdvisoryID] = e
	}
	st.plans = make(map[int]*Plan, len(s.Plans))
	for _, p := range s.Plans {
		st.plans[p.Day] = p
	}
	st.idempotency = make(map[string]*idempotencyRecord, len(s.Idempotency))
	for _, r := range s.Idempotency {
		st.idempotency[r.Caller+"\x00"+r.Key] = r
	}
	st.highestDay = s.HighestDay
}

// replaceState atomically rewrites the log with a single snapshot record and
// loads it. Caller holds st.mu.
func (st *State) replaceState(s *snapshotContent) error {
	rec := logRecord{Type: "snapshot", Data: mustJSON(s)}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	tmp := filepath.Join(st.dataDir, logFileName+".tmp")
	tf, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := tf.Write(line); err != nil {
		tf.Close()
		return err
	}
	if err := tf.Sync(); err != nil {
		tf.Close()
		return err
	}
	if err := tf.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(st.dataDir, logFileName)); err != nil {
		return err
	}
	if d, err := os.Open(st.dataDir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}

	st.logFile.Close()
	f, err := os.OpenFile(filepath.Join(st.dataDir, logFileName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Printf("reopen log after replace failed: %v", err)
		return err
	}
	st.logFile = f
	st.loadSnapshot(s)
	return nil
}

// snapshot returns a deterministic snapshot of the current state.
func (st *State) snapshot() *snapshotContent {
	teams := make([]teamSnapshot, 0, len(st.teams))
	for id, tok := range st.teams {
		teams = append(teams, teamSnapshot{id, tok})
	}
	sort.Slice(teams, func(i, j int) bool { return teams[i].TeamID < teams[j].TeamID })

	tokensHeld := make([]string, 0, len(st.tokensHeld))
	for t := range st.tokensHeld {
		tokensHeld = append(tokensHeld, t)
	}
	sort.Strings(tokensHeld)

	deps := make([]*Deployment, 0, len(st.deployments))
	for _, d := range st.deployments {
		deps = append(deps, d)
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].DeploymentID < deps[j].DeploymentID })

	rels := make([]releaseSnapshot, 0)
	for pkg, vers := range st.releases {
		for ver, day := range vers {
			rels = append(rels, releaseSnapshot{pkg, ver, day})
		}
	}
	sort.Slice(rels, func(i, j int) bool {
		if rels[i].Package != rels[j].Package {
			return rels[i].Package < rels[j].Package
		}
		return rels[i].Version < rels[j].Version
	})

	advs := make([]*Advisory, 0, len(st.advisories))
	for _, a := range st.advisories {
		advs = append(advs, a)
	}
	sort.Slice(advs, func(i, j int) bool { return advs[i].AdvisoryID < advs[j].AdvisoryID })

	exps := make([]*Exposure, 0, len(st.exposures))
	for _, e := range st.exposures {
		exps = append(exps, e)
	}
	sort.Slice(exps, func(i, j int) bool {
		if exps[i].DeploymentID != exps[j].DeploymentID {
			return exps[i].DeploymentID < exps[j].DeploymentID
		}
		return exps[i].AdvisoryID < exps[j].AdvisoryID
	})

	plans := make([]*Plan, 0, len(st.plans))
	for _, p := range st.plans {
		plans = append(plans, p)
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].Day < plans[j].Day })

	idem := make([]*idempotencyRecord, 0, len(st.idempotency))
	for _, r := range st.idempotency {
		idem = append(idem, r)
	}
	sort.Slice(idem, func(i, j int) bool {
		if idem[i].Caller != idem[j].Caller {
			return idem[i].Caller < idem[j].Caller
		}
		return idem[i].Key < idem[j].Key
	})

	return &snapshotContent{
		Teams:        teams,
		FeedToken:    st.feedToken,
		ScannerToken: st.scannerToken,
		OpsToken:     st.opsToken,
		TokensHeld:   tokensHeld,
		Deployments:  deps,
		Releases:     rels,
		Advisories:   advs,
		Exposures:    exps,
		Plans:        plans,
		Idempotency:  idem,
		HighestDay:   st.highestDay,
	}
}

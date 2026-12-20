package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

const logFileName = "log.jsonl"

type exposureCacheEntry struct {
	ex     *Exposure
	teamID string
	dep    *Deployment
	adv    *Advisory
	ver    version
}

type pendingEntry struct {
	seq  uint64
	line []byte
}

// State holds all mutable service state, guarded by mu. It is rebuilt from an
// append-only JSON-lines log on startup. Writes are applied under mu and
// queued for a single committer goroutine that group-commits (one write+fsync
// per batch); responders wait until their sequence is durable, and reads wait
// until the state they observed is durable.
type State struct {
	mu   sync.Mutex
	cond *sync.Cond

	dataDir string
	logFile *os.File
	logSize int64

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

	exposureCache      []exposureCacheEntry
	exposureCacheDirty bool
	summaryCache       summaryEnvelope
	summaryCacheDirty  bool

	// group commit state, guarded by mu
	pending       []pendingEntry
	stateSeq      uint64
	durableSeq    uint64
	idemSeq       map[string]uint64 // completion sequence for pending idempotency records
	commitErr     error
	replacing     bool
	closed        bool
	commitWake    chan struct{}
	stopCh        chan struct{}
	committerDone chan struct{}
}

func newEmptyState(dataDir string) *State {
	st := &State{
		dataDir:            dataDir,
		teams:              map[string]string{},
		tokensHeld:         map[string]bool{},
		deployments:        map[string]*Deployment{},
		releases:           map[string]map[string]int{},
		advisories:         map[string]*Advisory{},
		exposures:          map[string]*Exposure{},
		plans:              map[int]*Plan{},
		idempotency:        map[string]*idempotencyRecord{},
		idemSeq:            map[string]uint64{},
		exposureCacheDirty: true,
		summaryCacheDirty:  true,
		commitWake:         make(chan struct{}, 1),
		stopCh:             make(chan struct{}),
		committerDone:      make(chan struct{}),
	}
	st.cond = sync.NewCond(&st.mu)
	return st
}

// Hooks kept as variables for tests.
var syncLogFile = func(f *os.File) error { return f.Sync() }

var syncDirHook = syncDirectory

func syncDirectory(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

func syncDir(dir string) {
	syncDirHook(dir)
}

func NewState(dataDir string) (*State, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	st := newEmptyState(dataDir)
	if err := st.replay(); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, logFileName)
	_, statErr := os.Stat(path)
	created := os.IsNotExist(statErr)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	if created {
		// Make the new directory entry durable before the first write.
		_ = f.Sync()
		syncDir(dataDir)
	}
	st.logFile = f
	if fi, err := f.Stat(); err == nil {
		st.logSize = fi.Size()
	}
	go st.committerLoop()
	return st, nil
}

// Close flushes pending writes, stops the committer and closes the log file.
func (st *State) Close() error {
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return nil
	}
	for st.durableSeq < st.stateSeq && st.commitErr == nil {
		st.cond.Wait()
	}
	st.closed = true
	st.mu.Unlock()
	close(st.stopCh)
	<-st.committerDone
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.logFile != nil {
		err := st.logFile.Close()
		st.logFile = nil
		return err
	}
	return nil
}

func (st *State) signalCommitter() {
	select {
	case st.commitWake <- struct{}{}:
	default:
	}
}

func (st *State) committerLoop() {
	defer close(st.committerDone)
	for {
		select {
		case <-st.commitWake:
		case <-st.stopCh:
			return
		}
		for {
			st.mu.Lock()
			if st.commitErr != nil {
				st.mu.Unlock()
				return
			}
			if len(st.pending) == 0 {
				st.mu.Unlock()
				break
			}
			batch := st.pending
			st.pending = nil
			oldSize := st.logSize
			f := st.logFile
			st.mu.Unlock()

			size, err := writeAndSync(f, batch)
			st.mu.Lock()
			if err != nil {
				if f != nil {
					_ = f.Truncate(oldSize)
					_ = f.Sync()
				}
				st.commitErr = err
				st.cond.Broadcast()
				st.mu.Unlock()
				return
			}
			lastSeq := batch[len(batch)-1].seq
			if lastSeq > st.durableSeq {
				st.durableSeq = lastSeq
			}
			st.logSize = oldSize + size
			st.cond.Broadcast()
			st.mu.Unlock()
		}
	}
}

func writeAndSync(f *os.File, batch []pendingEntry) (int64, error) {
	var buf bytes.Buffer
	for _, e := range batch {
		buf.Write(e.line)
	}
	data := buf.Bytes()
	n, err := f.Write(data)
	if err != nil {
		return 0, err
	}
	if n != len(data) {
		return 0, errors.New("short write to log")
	}
	if err := syncLogFile(f); err != nil {
		return 0, err
	}
	return int64(len(data)), nil
}

// replay rebuilds state from the append-only log. A partial trailing line or
// a complete-but-unparseable last line (from a crash during a write that had
// not been answered) is discarded and truncated so the next start is clean. A
// bad line in the middle is still fatal.
func (st *State) replay() error {
	path := filepath.Join(st.dataDir, logFileName)
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	r := bufio.NewReaderSize(f, 1<<16)
	var offset, validEnd int64
	truncate := false
	for {
		line, rerr := r.ReadBytes('\n')
		if len(line) > 0 {
			last := rerr == io.EOF
			if !last {
				if _, perr := r.Peek(1); perr == io.EOF {
					last = true
				}
			}
			complete := line[len(line)-1] == '\n'
			if !complete && last {
				// Partial trailing line: never acknowledged. Discard it.
				truncate = true
				break
			}
			trimmed := bytes.TrimSpace(line)
			var rec logRecord
			if len(trimmed) > 0 {
				if jerr := json.Unmarshal(trimmed, &rec); jerr != nil {
					if last {
						truncate = true
						break
					}
					f.Close()
					return fmt.Errorf("replay: bad log line at offset %d: %v", offset, jerr)
				}
				if aerr := applyLogRecordSafe(st, rec); aerr != nil {
					if last {
						truncate = true
						break
					}
					f.Close()
					return fmt.Errorf("replay: offset %d: %v", offset, aerr)
				}
			}
			offset += int64(len(line))
			validEnd = offset
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	f.Close()
	if truncate {
		if err := os.Truncate(path, validEnd); err != nil {
			return err
		}
		if tf, err := os.OpenFile(path, os.O_WRONLY, 0o644); err == nil {
			_ = tf.Sync()
			_ = tf.Close()
		}
		// A failing last record (for example a corrupt batch whose earlier
		// sub-records were already applied) may have mutated state before it
		// was discarded. Rebuild from the clean prefix so state matches the
		// truncated log.
		st.clearLoadedState()
		return st.replay()
	}
	st.logSize = validEnd
	return nil
}

// clearLoadedState resets the state derived from the log so replay can rebuild
// it from a clean prefix.
func (st *State) clearLoadedState() {
	st.teams = map[string]string{}
	st.feedToken = ""
	st.scannerToken = ""
	st.opsToken = ""
	st.tokensHeld = map[string]bool{}
	st.deployments = map[string]*Deployment{}
	st.releases = map[string]map[string]int{}
	st.advisories = map[string]*Advisory{}
	st.exposures = map[string]*Exposure{}
	st.plans = map[int]*Plan{}
	st.idempotency = map[string]*idempotencyRecord{}
	st.idemSeq = map[string]uint64{}
	st.highestDay = 0
	st.exposureCache = nil
	st.exposureCacheDirty = true
	st.summaryCache = summaryEnvelope{}
	st.summaryCacheDirty = true
}

// applyLogRecordSafe turns a panic while applying a corrupt log record into an
// error so replay can discard a bad trailing line or reject a bad middle line
// instead of crashing the process.
func applyLogRecordSafe(st *State, rec logRecord) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("replay panic: %v", r)
		}
	}()
	return st.applyLogRecord(rec)
}

func (st *State) applyLogRecord(rec logRecord) error {
	switch rec.Type {
	case "snapshot":
		var s snapshotContent
		if err := json.Unmarshal(rec.Data, &s); err != nil {
			return err
		}
		if err := validateSnapshot(&s); err != nil {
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
	case "batch":
		var recs []logRecord
		if err := json.Unmarshal(rec.Data, &recs); err != nil {
			return err
		}
		for _, sub := range recs {
			if err := st.applyLogRecord(sub); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unknown log record type %q", rec.Type)
	}
	return nil
}

// waitSeqLocked waits until seq is durable. Caller holds st.mu; cond.Wait
// releases it while waiting. Returns the persistence error if one occurred.
func (st *State) waitSeqLocked(seq uint64) error {
	for {
		if st.commitErr != nil {
			return st.commitErr
		}
		if st.durableSeq >= seq {
			return nil
		}
		st.cond.Wait()
	}
}

// waitForDurableLocked waits until all state currently applied is durable.
// Caller holds st.mu.
func (st *State) waitForDurableLocked() error {
	for {
		if st.commitErr != nil {
			return st.commitErr
		}
		if st.durableSeq >= st.stateSeq {
			return nil
		}
		st.cond.Wait()
	}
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
	st.summaryCacheDirty = true
	rec := logRecordOf("release", releaseSnapshot{pkg, ver, day})
	return &rec
}

func (st *State) applyAdvisory(adv *Advisory) *logRecord {
	st.advisories[adv.AdvisoryID] = adv
	for depID, dep := range st.deployments {
		for _, p := range dep.Packages {
			if p.Package == adv.Package && adv.containsVersion(p.Version) {
				key := depID + "\x00" + adv.AdvisoryID
				if _, exists := st.exposures[key]; !exists {
					st.exposures[key] = &Exposure{
						DeploymentID: depID,
						AdvisoryID:   adv.AdvisoryID,
						Package:      adv.Package,
						Version:      p.Version,
						OpenedDay:    adv.PublishedDay,
						FixBy:        fixBy(adv.Severity, adv.PublishedDay),
					}
					st.exposureCacheDirty = true
				}
				break
			}
		}
	}
	if adv.PublishedDay > st.highestDay {
		st.highestDay = adv.PublishedDay
	}
	st.summaryCacheDirty = true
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
	st.summaryCacheDirty = true
	rec := logRecordOf("exploited", exploitedSnapshot{advisoryID, day})
	return &rec
}

func (st *State) applyScan(deploymentID string, day int, packages []PackageVersion) *logRecord {
	dep := st.deployments[deploymentID]
	if packages == nil {
		packages = []PackageVersion{}
	}
	dep.Packages = append([]PackageVersion(nil), packages...)
	if dep.Packages == nil {
		dep.Packages = []PackageVersion{}
	}
	d := day
	dep.LastScanDay = &d
	st.recomputeDeploymentExposures(deploymentID, day)
	if day > st.highestDay {
		st.highestDay = day
	}
	st.summaryCacheDirty = true
	rec := logRecordOf("scan", scanSnapshot{deploymentID, day, packages})
	return &rec
}

func (st *State) applyChange(deploymentID string, day int, crit *int, windows []int) *logRecord {
	dep := st.deployments[deploymentID]
	if crit != nil {
		dep.Criticality = *crit
	}
	if windows != nil {
		dep.Windows = append([]int(nil), windows...)
	}
	if day > st.highestDay {
		st.highestDay = day
	}
	st.summaryCacheDirty = true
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
	st.summaryCacheDirty = true
	rec := logRecordOf("token", tokenSnapshot{kind, teamID, token, day})
	return &rec
}

func (st *State) applyPlan(day, slots int, upgrades []Upgrade) *logRecord {
	if upgrades == nil {
		upgrades = []Upgrade{}
	}
	st.plans[day] = &Plan{Day: day, Slots: slots, Upgrades: upgrades}
	if day > st.highestDay {
		st.highestDay = day
	}
	st.summaryCacheDirty = true
	rec := logRecordOf("plan", planSnapshot{day, slots, upgrades})
	return &rec
}

// recomputeDeploymentExposures re-evaluates every advisory against a
// deployment's freshly reported packages, opening, updating or closing
// exposures as needed. An already-open exposure keeps opened_day and fix_by
// and only its version is updated; a reopened exposure is new.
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
				if ex.Version != ver {
					ex.Version = ver
					st.exposureCacheDirty = true
				}
			} else {
				st.exposures[key] = &Exposure{
					DeploymentID: depID,
					AdvisoryID:   advID,
					Package:      adv.Package,
					Version:      ver,
					OpenedDay:    day,
					FixBy:        fixBy(adv.Severity, day),
				}
				st.exposureCacheDirty = true
			}
		} else if _, ok := st.exposures[key]; ok {
			delete(st.exposures, key)
			st.exposureCacheDirty = true
		}
	}
}

// loadSnapshot replaces all state from snapshot content.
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
		if d.Packages == nil {
			d.Packages = []PackageVersion{}
		}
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
		if p.Upgrades == nil {
			p.Upgrades = []Upgrade{}
		}
		st.plans[p.Day] = p
	}
	st.idempotency = make(map[string]*idempotencyRecord, len(s.Idempotency))
	for _, r := range s.Idempotency {
		st.idempotency[r.Caller+"\x00"+r.Key] = r
	}
	st.idemSeq = map[string]uint64{}
	st.highestDay = s.HighestDay
	st.exposureCacheDirty = true
	st.summaryCacheDirty = true
}

// replaceState atomically rewrites the log with a single snapshot record and
// loads it. Caller holds st.mu. Pending writes are flushed first and new
// writers are blocked while the rewrite is in progress.
func (st *State) replaceState(s *snapshotContent) error {
	rec := logRecord{Type: "snapshot", Data: mustJSON(s)}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	st.replacing = true
	err = st.waitForDurableLocked()
	if err != nil {
		st.replacing = false
		st.cond.Broadcast()
		return err
	}
	fail := func(e error) error {
		st.replacing = false
		st.cond.Broadcast()
		return e
	}

	path := filepath.Join(st.dataDir, logFileName)
	tmp := path + ".tmp"
	tf, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fail(err)
	}
	if _, err := tf.Write(line); err != nil {
		tf.Close()
		os.Remove(tmp)
		return fail(err)
	}
	if err := tf.Sync(); err != nil {
		tf.Close()
		os.Remove(tmp)
		return fail(err)
	}
	if err := tf.Close(); err != nil {
		os.Remove(tmp)
		return fail(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fail(err)
	}
	syncDir(st.dataDir)

	if st.logFile != nil {
		st.logFile.Close()
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		st.logFile = nil
		st.replacing = false
		st.cond.Broadcast()
		log.Printf("reopen log after replace failed: %v", err)
		return err
	}
	st.logFile = f
	st.logSize = int64(len(line))
	st.loadSnapshot(s)
	st.replacing = false
	st.cond.Broadcast()
	return nil
}

// sortedExposureEntries returns open exposures sorted by deployment_id then
// advisory_id, cached until exposures change.
func (st *State) sortedExposureEntries() []exposureCacheEntry {
	if !st.exposureCacheDirty {
		return st.exposureCache
	}
	entries := make([]exposureCacheEntry, 0, len(st.exposures))
	for _, ex := range st.exposures {
		team := ""
		dep := st.deployments[ex.DeploymentID]
		if dep != nil {
			team = dep.TeamID
		}
		entries = append(entries, exposureCacheEntry{
			ex:     ex,
			teamID: team,
			dep:    dep,
			adv:    st.advisories[ex.AdvisoryID],
			ver:    parseVersion(ex.Version),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i].ex, entries[j].ex
		if a.DeploymentID != b.DeploymentID {
			return a.DeploymentID < b.DeploymentID
		}
		return a.AdvisoryID < b.AdvisoryID
	})
	st.exposureCache = entries
	st.exposureCacheDirty = false
	return entries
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

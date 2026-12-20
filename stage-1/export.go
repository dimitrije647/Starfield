package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"
)

// The export format is versioned and the integrity check covers the content
// bytes only (canonicalized JSON), not any code version, so a later stage of
// the service can import this stage's export.
const exportFormat = "exposure-export-v1"

type exportDoc struct {
	Format   string          `json:"format"`
	Checksum string          `json:"checksum"`
	Content  json.RawMessage `json:"content"`
}

func canonicalJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var extra interface{}
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing data after JSON value")
	}
	return json.Marshal(v)
}

func contentChecksum(content []byte) (string, error) {
	canon, err := canonicalJSON(content)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:]), nil
}

// handleExport returns the state-transfer document.
func (st *State) handleExport(w http.ResponseWriter, r *http.Request) {
	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	snap := st.snapshot()
	contentBytes, err := json.Marshal(snap)
	if err != nil {
		st.mu.Unlock()
		writeError(w, 500, "internal", "failed to marshal state")
		return
	}
	st.mu.Unlock()

	checksum, err := contentChecksum(contentBytes)
	if err != nil {
		writeError(w, 500, "internal", "failed to checksum state")
		return
	}
	doc := exportDoc{
		Format:   exportFormat,
		Checksum: checksum,
		Content:  json.RawMessage(contentBytes),
	}
	out, err := json.Marshal(doc)
	if err != nil {
		writeError(w, 500, "internal", "failed to marshal document")
		return
	}
	writeRaw(w, 200, out)
}

// handleImport validates and replaces all state from an export document.
func (st *State) handleImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, 422, "validation_failed", "failed to read body")
		return
	}
	m, err := objectFields(json.RawMessage(body))
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	if err := checkFields(m, "format", "checksum", "content"); err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	format, err := requireString(m, "format")
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	if format != exportFormat {
		writeError(w, 422, "validation_failed", "document was not produced by this service")
		return
	}
	checksum, err := requireString(m, "checksum")
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	contentRaw, ok := m["content"]
	if !ok {
		writeError(w, 422, "validation_failed", "missing field \"content\"")
		return
	}
	trimmed := bytes.TrimSpace(contentRaw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		writeError(w, 422, "validation_failed", "invalid document content")
		return
	}
	want, err := contentChecksum(trimmed)
	if err != nil {
		writeError(w, 422, "validation_failed", "invalid document content")
		return
	}
	if want != checksum {
		writeError(w, 422, "validation_failed", "document checksum mismatch")
		return
	}

	var snap snapshotContent
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&snap); err != nil {
		writeError(w, 422, "validation_failed", "invalid document content")
		return
	}
	var extra interface{}
	if err := dec.Decode(&extra); err != io.EOF {
		writeError(w, 422, "validation_failed", "invalid document content")
		return
	}
	if err := validateSnapshot(&snap); err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}

	st.mu.Lock()
	err = st.replaceState(&snap)
	st.mu.Unlock()
	if err != nil {
		log.Printf("import persist error: %v", err)
		fatalPersist(err)
		return
	}
	w.WriteHeader(204)
}

// handleReset replaces all state from the §4 reset body.
func (st *State) handleReset(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, 422, "validation_failed", "failed to read body")
		return
	}
	m, err := objectFields(json.RawMessage(body))
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	teams, deployments, feed, scanner, ops, err := validateResetBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}

	held := []string{feed, scanner, ops}
	for _, t := range teams {
		held = append(held, t.Token)
	}
	sort.Strings(held)

	snap := &snapshotContent{
		Teams:        teams,
		FeedToken:    feed,
		ScannerToken: scanner,
		OpsToken:     ops,
		TokensHeld:   held,
		Deployments:  deployments,
		Releases:     []releaseSnapshot{},
		Advisories:   []*Advisory{},
		Exposures:    []*Exposure{},
		Plans:        []*Plan{},
		Idempotency:  []*idempotencyRecord{},
		HighestDay:   0,
	}

	st.mu.Lock()
	err = st.replaceState(snap)
	st.mu.Unlock()
	if err != nil {
		log.Printf("reset persist error: %v", err)
		fatalPersist(err)
		return
	}
	w.WriteHeader(204)
}

// ---- full snapshot validation for import ----

func validateWindowsSlice(windows []int) error {
	if len(windows) == 0 {
		return errors.New("windows must be non-empty")
	}
	seen := map[int]bool{}
	for _, w := range windows {
		if w < 0 || w > 6 {
			return errors.New("windows must be between 0 and 6")
		}
		if seen[w] {
			return errors.New("windows must be distinct")
		}
		seen[w] = true
	}
	return nil
}

func validateRangesSlice(ranges []Range) error {
	if len(ranges) < 1 || len(ranges) > 10 {
		return errors.New("ranges must have 1 to 10 entries")
	}
	for _, r := range ranges {
		if r.Introduced != nil && !isValidVersion(*r.Introduced) {
			return errors.New("invalid introduced version")
		}
		if r.Fixed != nil && !isValidVersion(*r.Fixed) {
			return errors.New("invalid fixed version")
		}
		if r.Introduced != nil && r.Fixed != nil && compareVersions(*r.Introduced, *r.Fixed) >= 0 {
			return errors.New("introduced must be older than fixed")
		}
	}
	return nil
}

func validateSnapshot(s *snapshotContent) error {
	if s.Teams == nil || s.TokensHeld == nil || s.Deployments == nil ||
		s.Releases == nil || s.Advisories == nil || s.Exposures == nil ||
		s.Plans == nil || s.Idempotency == nil {
		return errors.New("missing state arrays in snapshot")
	}
	if !validDay(s.HighestDay) {
		return errors.New("bad highest day")
	}

	teamIDs := map[string]bool{}
	teamTokens := map[string]bool{}
	for _, t := range s.Teams {
		if !idRe.MatchString(t.TeamID) {
			return errors.New("invalid team_id")
		}
		if teamIDs[t.TeamID] {
			return errors.New("duplicate team")
		}
		if t.Token == "" {
			return errors.New("empty team token")
		}
		if teamTokens[t.Token] {
			return errors.New("duplicate token")
		}
		teamIDs[t.TeamID] = true
		teamTokens[t.Token] = true
	}

	freshEmpty := len(s.Teams) == 0 && len(s.TokensHeld) == 0 &&
		s.FeedToken == "" && s.ScannerToken == "" && s.OpsToken == ""
	if !freshEmpty {
		for _, tok := range []string{s.FeedToken, s.ScannerToken, s.OpsToken} {
			if tok == "" {
				return errors.New("empty token")
			}
			if teamTokens[tok] {
				return errors.New("duplicate token")
			}
			teamTokens[tok] = true
		}
	}

	held := map[string]bool{}
	if len(s.TokensHeld) == 0 && !freshEmpty {
		return errors.New("no held tokens")
	}
	for _, t := range s.TokensHeld {
		if t == "" {
			return errors.New("empty held token")
		}
		if held[t] {
			return errors.New("duplicate held token")
		}
		held[t] = true
	}
	if !freshEmpty {
		for _, t := range s.Teams {
			if !held[t.Token] {
				return errors.New("held tokens missing a team token")
			}
		}
		if !held[s.FeedToken] || !held[s.ScannerToken] || !held[s.OpsToken] {
			return errors.New("held tokens missing a caller token")
		}
	}

	depIDs := map[string]bool{}
	depPackages := map[string]map[string]string{}
	for _, d := range s.Deployments {
		if d == nil {
			return errors.New("null deployment")
		}
		if !idRe.MatchString(d.DeploymentID) {
			return errors.New("invalid deployment_id")
		}
		if depIDs[d.DeploymentID] {
			return errors.New("duplicate deployment")
		}
		if !teamIDs[d.TeamID] {
			return errors.New("deployment team unknown")
		}
		if d.Criticality < 1 || d.Criticality > 5 {
			return errors.New("criticality out of range")
		}
		if err := validateWindowsSlice(d.Windows); err != nil {
			return err
		}
		if d.Packages == nil {
			return errors.New("missing deployment packages array")
		}
		seen := map[string]bool{}
		last := ""
		pmap := map[string]string{}
		for _, p := range d.Packages {
			if !packageNameRe.MatchString(p.Package) {
				return errors.New("invalid package name")
			}
			if !isValidVersion(p.Version) {
				return errors.New("invalid version")
			}
			if seen[p.Package] || (last != "" && p.Package < last) {
				return errors.New("packages out of order or duplicate")
			}
			last = p.Package
			seen[p.Package] = true
			pmap[p.Package] = p.Version
		}
		if d.LastScanDay != nil {
			if !validDay(*d.LastScanDay) || *d.LastScanDay > s.HighestDay {
				return errors.New("bad last_scan_day")
			}
		} else if len(d.Packages) > 0 {
			return errors.New("packages without a scan")
		}
		depIDs[d.DeploymentID] = true
		depPackages[d.DeploymentID] = pmap
	}

	released := map[string]bool{}
	for _, r := range s.Releases {
		if !packageNameRe.MatchString(r.Package) {
			return errors.New("invalid package name")
		}
		if !isValidVersion(r.Version) {
			return errors.New("invalid version")
		}
		k := r.Package + "\x00" + r.Version
		if released[k] {
			return errors.New("duplicate release")
		}
		released[k] = true
		if !validDay(r.Day) || r.Day > s.HighestDay {
			return errors.New("bad release day")
		}
	}
	for _, d := range s.Deployments {
		for _, p := range d.Packages {
			if !released[p.Package+"\x00"+p.Version] {
				return errors.New("deployment runs an unreleased version")
			}
		}
	}

	advByID := map[string]*Advisory{}
	for _, a := range s.Advisories {
		if a == nil {
			return errors.New("null advisory")
		}
		if !idRe.MatchString(a.AdvisoryID) {
			return errors.New("invalid advisory_id")
		}
		if _, dup := advByID[a.AdvisoryID]; dup {
			return errors.New("duplicate advisory")
		}
		if !packageNameRe.MatchString(a.Package) {
			return errors.New("invalid package name")
		}
		if err := validateRangesSlice(a.Ranges); err != nil {
			return err
		}
		if a.Severity < 0 || a.Severity > 100 {
			return errors.New("severity out of range")
		}
		if a.Likelihood < 0 || a.Likelihood > 1000 {
			return errors.New("likelihood out of range")
		}
		if !validDay(a.PublishedDay) || a.PublishedDay > s.HighestDay {
			return errors.New("bad published_day")
		}
		if a.ExploitedDay != nil {
			if !validDay(*a.ExploitedDay) || *a.ExploitedDay < a.PublishedDay || *a.ExploitedDay > s.HighestDay {
				return errors.New("bad exploited_day")
			}
		}
		advByID[a.AdvisoryID] = a
	}

	expSeen := map[string]bool{}
	for _, e := range s.Exposures {
		if e == nil {
			return errors.New("null exposure")
		}
		if !depIDs[e.DeploymentID] {
			return errors.New("exposure deployment unknown")
		}
		adv := advByID[e.AdvisoryID]
		if adv == nil {
			return errors.New("exposure advisory unknown")
		}
		k := e.DeploymentID + "\x00" + e.AdvisoryID
		if expSeen[k] {
			return errors.New("duplicate exposure")
		}
		expSeen[k] = true
		if e.Package != adv.Package {
			return errors.New("exposure package mismatch")
		}
		if !isValidVersion(e.Version) {
			return errors.New("invalid exposure version")
		}
		if !adv.containsVersion(e.Version) {
			return errors.New("exposure version not in range")
		}
		if depPackages[e.DeploymentID][e.Package] != e.Version {
			return errors.New("exposure does not match deployment packages")
		}
		if !validDay(e.OpenedDay) || e.OpenedDay < adv.PublishedDay || e.OpenedDay > s.HighestDay {
			return errors.New("bad opened_day")
		}
		if e.FixBy != fixBy(adv.Severity, e.OpenedDay) {
			return errors.New("bad fix_by")
		}
	}

	planDays := map[int]bool{}
	for _, p := range s.Plans {
		if p == nil {
			return errors.New("null plan")
		}
		if !validDay(p.Day) || p.Day > s.HighestDay {
			return errors.New("bad plan day")
		}
		if planDays[p.Day] {
			return errors.New("duplicate plan day")
		}
		planDays[p.Day] = true
		if p.Slots < 0 || p.Slots > 1000 {
			return errors.New("slots out of range")
		}
		if p.Upgrades == nil {
			return errors.New("missing upgrades array")
		}
		if len(p.Upgrades) > p.Slots {
			return errors.New("too many upgrades")
		}
		seenUpgrade := map[string]bool{}
		for _, u := range p.Upgrades {
			if !depIDs[u.DeploymentID] {
				return errors.New("plan deployment unknown")
			}
			if !packageNameRe.MatchString(u.Package) {
				return errors.New("invalid plan package")
			}
			if !isValidVersion(u.Version) {
				return errors.New("invalid plan version")
			}
			if !released[u.Package+"\x00"+u.Version] {
				return errors.New("plan version not released")
			}
			uk := u.DeploymentID + "\x00" + u.Package
			if seenUpgrade[uk] {
				return errors.New("duplicate plan upgrade")
			}
			seenUpgrade[uk] = true
		}
	}

	idemSeen := map[string]bool{}
	for _, rec := range s.Idempotency {
		if rec == nil {
			return errors.New("null idempotency record")
		}
		validCaller := false
		switch rec.Caller {
		case "feed", "scanner", "ops":
			validCaller = true
		default:
			if strings.HasPrefix(rec.Caller, "team:") {
				validCaller = teamIDs[strings.TrimPrefix(rec.Caller, "team:")]
			}
		}
		if !validCaller {
			return errors.New("bad idempotency caller")
		}
		if rec.Key == "" || utf8.RuneCountInString(rec.Key) > 200 {
			return errors.New("bad idempotency key")
		}
		ck := rec.Caller + "\x00" + rec.Key
		if idemSeen[ck] {
			return errors.New("duplicate idempotency record")
		}
		idemSeen[ck] = true
		if !strings.HasPrefix(rec.Path, "/") {
			return errors.New("bad idempotency path")
		}
		if rec.Status < 100 || rec.Status > 599 {
			return errors.New("bad idempotency status")
		}
		bt := bytes.TrimSpace([]byte(rec.Body))
		if len(bt) == 0 || bt[0] != '{' || !json.Valid(bt) {
			return errors.New("bad idempotency body")
		}
		if len(bytes.TrimSpace(rec.ResponseBody)) == 0 || !json.Valid(rec.ResponseBody) {
			return errors.New("bad idempotency response")
		}
	}

	return nil
}

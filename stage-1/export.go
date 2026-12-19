package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
)

const exportFormat = "exposure-export-v1"

type exportDoc struct {
	Format   string          `json:"format"`
	Checksum string          `json:"checksum"`
	Content  json.RawMessage `json:"content"`
}

// handleExport returns the state-transfer document.
func (st *State) handleExport(w http.ResponseWriter, r *http.Request) {
	st.mu.Lock()
	snap := st.snapshot()
	contentBytes, err := json.Marshal(snap)
	if err != nil {
		st.mu.Unlock()
		writeError(w, 500, "internal", "failed to marshal state")
		return
	}
	sum := sha256.Sum256(contentBytes)
	doc := exportDoc{
		Format:   exportFormat,
		Checksum: hex.EncodeToString(sum[:]),
		Content:  json.RawMessage(contentBytes),
	}
	out, err := json.Marshal(doc)
	st.mu.Unlock()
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
		writeError(w, 422, "validation_failed", "invalid document")
		return
	}
	if err := checkFields(m, "format", "checksum", "content"); err != nil {
		writeError(w, 422, "validation_failed", "invalid document")
		return
	}
	format, err := requireString(m, "format")
	if err != nil || format != exportFormat {
		writeError(w, 422, "validation_failed", "document was not produced by this service")
		return
	}
	checksum, err := requireString(m, "checksum")
	if err != nil {
		writeError(w, 422, "validation_failed", "invalid document")
		return
	}
	contentRaw, ok := m["content"]
	if !ok {
		writeError(w, 422, "validation_failed", "invalid document")
		return
	}
	sum := sha256.Sum256(contentRaw)
	if hex.EncodeToString(sum[:]) != checksum {
		writeError(w, 422, "validation_failed", "document checksum mismatch")
		return
	}

	var snap snapshotContent
	if err := json.Unmarshal(contentRaw, &snap); err != nil {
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
		writeError(w, 500, "internal", "failed to persist state")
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
		writeError(w, 500, "internal", "failed to persist state")
		return
	}
	w.WriteHeader(204)
}

func validateResetBody(m map[string]json.RawMessage) ([]teamSnapshot, []*Deployment, string, string, string, error) {
	if err := checkFields(m, "teams", "deployments", "feed_token", "scanner_token", "ops_token"); err != nil {
		return nil, nil, "", "", "", err
	}
	teamsRaw, ok := m["teams"]
	if !ok {
		return nil, nil, "", "", "", errors.New("missing field \"teams\"")
	}
	teamArr, err := parseArray(teamsRaw)
	if err != nil {
		return nil, nil, "", "", "", err
	}
	teams := make([]teamSnapshot, 0, len(teamArr))
	teamIDs := map[string]bool{}
	tokens := map[string]bool{}
	for _, traw := range teamArr {
		tm, err := objectFields(traw)
		if err != nil {
			return nil, nil, "", "", "", err
		}
		if err := checkFields(tm, "team_id", "token"); err != nil {
			return nil, nil, "", "", "", err
		}
		id, err := requireString(tm, "team_id")
		if err != nil {
			return nil, nil, "", "", "", err
		}
		if !idRe.MatchString(id) {
			return nil, nil, "", "", "", fmt.Errorf("invalid team_id %q", id)
		}
		if teamIDs[id] {
			return nil, nil, "", "", "", fmt.Errorf("duplicate team_id %q", id)
		}
		tok, err := requireString(tm, "token")
		if err != nil {
			return nil, nil, "", "", "", err
		}
		if tok == "" {
			return nil, nil, "", "", "", errors.New("token must be non-empty")
		}
		if tokens[tok] {
			return nil, nil, "", "", "", errors.New("duplicate token")
		}
		teamIDs[id] = true
		tokens[tok] = true
		teams = append(teams, teamSnapshot{id, tok})
	}

	feed, err := requireString(m, "feed_token")
	if err != nil {
		return nil, nil, "", "", "", err
	}
	scanner, err := requireString(m, "scanner_token")
	if err != nil {
		return nil, nil, "", "", "", err
	}
	ops, err := requireString(m, "ops_token")
	if err != nil {
		return nil, nil, "", "", "", err
	}
	for _, tok := range []string{feed, scanner, ops} {
		if tok == "" {
			return nil, nil, "", "", "", errors.New("token must be non-empty")
		}
		if tokens[tok] {
			return nil, nil, "", "", "", errors.New("duplicate token")
		}
		tokens[tok] = true
	}

	depsRaw, ok := m["deployments"]
	if !ok {
		return nil, nil, "", "", "", errors.New("missing field \"deployments\"")
	}
	depArr, err := parseArray(depsRaw)
	if err != nil {
		return nil, nil, "", "", "", err
	}
	deployments := make([]*Deployment, 0, len(depArr))
	depIDs := map[string]bool{}
	for _, draw := range depArr {
		dm, err := objectFields(draw)
		if err != nil {
			return nil, nil, "", "", "", err
		}
		if err := checkFields(dm, "deployment_id", "team_id", "criticality", "windows"); err != nil {
			return nil, nil, "", "", "", err
		}
		id, err := requireString(dm, "deployment_id")
		if err != nil {
			return nil, nil, "", "", "", err
		}
		if !idRe.MatchString(id) {
			return nil, nil, "", "", "", fmt.Errorf("invalid deployment_id %q", id)
		}
		if depIDs[id] {
			return nil, nil, "", "", "", fmt.Errorf("duplicate deployment_id %q", id)
		}
		tid, err := requireString(dm, "team_id")
		if err != nil {
			return nil, nil, "", "", "", err
		}
		if !teamIDs[tid] {
			return nil, nil, "", "", "", fmt.Errorf("deployment team_id %q not listed", tid)
		}
		crit, err := requireInt(dm, "criticality")
		if err != nil {
			return nil, nil, "", "", "", err
		}
		if crit < 1 || crit > 5 {
			return nil, nil, "", "", "", errors.New("criticality must be between 1 and 5")
		}
		windowsRaw, ok := dm["windows"]
		if !ok {
			return nil, nil, "", "", "", errors.New("missing field \"windows\"")
		}
		windows, err := parseWindows(windowsRaw)
		if err != nil {
			return nil, nil, "", "", "", err
		}
		depIDs[id] = true
		deployments = append(deployments, &Deployment{
			DeploymentID: id,
			TeamID:       tid,
			Criticality:  crit,
			Windows:      windows,
			Packages:     []PackageVersion{},
			LastScanDay:  nil,
		})
	}

	return teams, deployments, feed, scanner, ops, nil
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
	for _, tok := range []string{s.FeedToken, s.ScannerToken, s.OpsToken} {
		if tok == "" {
			return errors.New("empty token")
		}
		if teamTokens[tok] {
			return errors.New("duplicate token")
		}
		teamTokens[tok] = true
	}

	held := map[string]bool{}
	for _, t := range s.TokensHeld {
		if t == "" {
			return errors.New("empty held token")
		}
		held[t] = true
	}
	for _, t := range s.Teams {
		if !held[t.Token] {
			return errors.New("held tokens missing a team token")
		}
	}
	if !held[s.FeedToken] || !held[s.ScannerToken] || !held[s.OpsToken] {
		return errors.New("held tokens missing a caller token")
	}

	depIDs := map[string]bool{}
	for _, d := range s.Deployments {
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
		seen := map[string]bool{}
		for _, p := range d.Packages {
			if !packageNameRe.MatchString(p.Package) {
				return errors.New("invalid package name")
			}
			if !isValidVersion(p.Version) {
				return errors.New("invalid version")
			}
			if seen[p.Package] {
				return errors.New("duplicate package")
			}
			seen[p.Package] = true
		}
		if d.LastScanDay != nil && *d.LastScanDay < 0 {
			return errors.New("bad last_scan_day")
		}
		depIDs[d.DeploymentID] = true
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
		if r.Day < 0 {
			return errors.New("bad release day")
		}
	}

	// deployment packages must reference released versions
	for _, d := range s.Deployments {
		for _, p := range d.Packages {
			if !released[p.Package+"\x00"+p.Version] {
				return errors.New("deployment runs an unreleased version")
			}
		}
	}

	advIDs := map[string]bool{}
	for _, a := range s.Advisories {
		if !idRe.MatchString(a.AdvisoryID) {
			return errors.New("invalid advisory_id")
		}
		if advIDs[a.AdvisoryID] {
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
		if a.PublishedDay < 0 {
			return errors.New("bad published_day")
		}
		if a.ExploitedDay != nil && *a.ExploitedDay < a.PublishedDay {
			return errors.New("exploited before published")
		}
		advIDs[a.AdvisoryID] = true
	}

	expSeen := map[string]bool{}
	for _, e := range s.Exposures {
		if !depIDs[e.DeploymentID] {
			return errors.New("exposure deployment unknown")
		}
		if !advIDs[e.AdvisoryID] {
			return errors.New("exposure advisory unknown")
		}
		k := e.DeploymentID + "\x00" + e.AdvisoryID
		if expSeen[k] {
			return errors.New("duplicate exposure")
		}
		expSeen[k] = true
		var adv *Advisory
		for _, a := range s.Advisories {
			if a.AdvisoryID == e.AdvisoryID {
				adv = a
				break
			}
		}
		if adv == nil {
			return errors.New("exposure advisory missing")
		}
		if e.Package != adv.Package {
			return errors.New("exposure package mismatch")
		}
		if !isValidVersion(e.Version) {
			return errors.New("invalid exposure version")
		}
		if !adv.containsVersion(e.Version) {
			return errors.New("exposure version not in range")
		}
		if e.OpenedDay < 0 {
			return errors.New("bad opened_day")
		}
		if e.FixBy != fixBy(adv.Severity, e.OpenedDay) {
			return errors.New("bad fix_by")
		}
	}

	for _, p := range s.Plans {
		if p.Day < 0 {
			return errors.New("bad plan day")
		}
		if p.Slots < 0 || p.Slots > 1000 {
			return errors.New("slots out of range")
		}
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
		}
	}

	for _, rec := range s.Idempotency {
		if rec.Caller == "" || rec.Key == "" || len(rec.Key) > 200 || rec.Path == "" {
			return errors.New("bad idempotency record")
		}
		if rec.Status < 100 || rec.Status > 599 {
			return errors.New("bad idempotency status")
		}
		if !json.Valid([]byte(rec.Body)) {
			return errors.New("bad idempotency body")
		}
		if !json.Valid(rec.ResponseBody) {
			return errors.New("bad idempotency response")
		}
	}

	if s.HighestDay < 0 {
		return errors.New("bad highest day")
	}
	return nil
}

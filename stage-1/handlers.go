package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
)

// fatalPersist is called when durable persistence fails after memory was
// already mutated. The process exits so a restart replays a consistent log.
var fatalPersist = func(err error) {
	log.Printf("persist error: %v", err)
	os.Exit(1)
}

type httpError struct {
	status  int
	code    string
	message string
}

type caller struct {
	kind   string // "feed" | "scanner" | "ops" | "team"
	teamID string
}

func (c caller) identity() string {
	switch c.kind {
	case "feed", "scanner", "ops":
		return c.kind
	case "team":
		return "team:" + c.teamID
	}
	return ""
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(errorJSON(code, message))
}

func writeRaw(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func errorJSON(code, message string) []byte {
	b, _ := json.Marshal(map[string]interface{}{
		"error": map[string]string{"code": code, "message": message},
	})
	return b
}

func (st *State) authenticate(r *http.Request) (caller, *httpError) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return caller{}, &httpError{401, "unauthenticated", "missing bearer token"}
	}
	token := h[len("Bearer "):]
	if token == "" {
		return caller{}, &httpError{401, "unauthenticated", "missing bearer token"}
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.feedToken != "" && token == st.feedToken {
		return caller{"feed", ""}, nil
	}
	if st.scannerToken != "" && token == st.scannerToken {
		return caller{"scanner", ""}, nil
	}
	if st.opsToken != "" && token == st.opsToken {
		return caller{"ops", ""}, nil
	}
	for id, tok := range st.teams {
		if tok != "" && tok == token {
			return caller{"team", id}, nil
		}
	}
	return caller{}, &httpError{401, "unauthenticated", "unknown token"}
}

// notAllowed writes 403 when the caller's kind is not in allowed.
func notAllowed(w http.ResponseWriter, c caller, allowed ...string) bool {
	for _, a := range allowed {
		if c.kind == a {
			return false
		}
	}
	writeError(w, 403, "forbidden", "caller is not allowed to make this call")
	return true
}

// canonicalize returns a stable JSON encoding of body for idempotency
// comparison. The body has already been validated as a JSON object.
func canonicalize(body []byte) string {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return ""
	}
	var extra interface{}
	if err := dec.Decode(&extra); err != io.EOF {
		return ""
	}
	out, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(out)
}

func idempotencyKey(r *http.Request) (string, *httpError) {
	key := r.Header.Get("Idempotency-Key")
	if err := validateIdempotencyKey(key); err != nil {
		return "", &httpError{422, "validation_failed", err.Error()}
	}
	return key, nil
}

func readObjectBody(r *http.Request) ([]byte, map[string]json.RawMessage, *httpError) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, nil, &httpError{422, "validation_failed", "failed to read body"}
	}
	m, err := objectFields(json.RawMessage(body))
	if err != nil {
		return nil, nil, &httpError{422, "validation_failed", err.Error()}
	}
	return body, m, nil
}

// waitDurableOrFatal waits (releasing the lock via cond.Wait) until applied
// state is durable. Caller holds st.mu; on failure it unlocks and exits.
func (st *State) waitDurableOrFatal() bool {
	if err := st.waitForDurableLocked(); err != nil {
		st.mu.Unlock()
		fatalPersist(err)
		return false
	}
	return true
}

// runIdempotent executes the shared tail of every idempotent state-changing
// POST: repeated-key replay, stale_time, the state transition, storing the
// completed response, and queueing it for the group committer. The response is
// written only after its log line is durable.
func (st *State) runIdempotent(
	w http.ResponseWriter,
	c caller,
	path, key, canon string,
	day int,
	apply func() (int, []byte, []logRecord),
) {
	id := c.identity()
	ckey := id + "\x00" + key

	st.mu.Lock()
	for st.replacing && st.commitErr == nil {
		st.cond.Wait()
	}
	if st.commitErr != nil {
		err := st.commitErr
		st.mu.Unlock()
		fatalPersist(err)
		return
	}

	if rec, ok := st.idempotency[ckey]; ok {
		if err := st.waitSeqLocked(st.idemSeq[ckey]); err != nil {
			st.mu.Unlock()
			fatalPersist(err)
			return
		}
		if rec.Path != path || rec.Body != canon {
			st.mu.Unlock()
			writeError(w, 409, "idempotency_key_reuse", "idempotency key reused with a different request")
			return
		}
		status := rec.Status
		respBody := append([]byte(nil), rec.ResponseBody...)
		st.mu.Unlock()
		writeRaw(w, status, respBody)
		return
	}

	var status int
	var respBody []byte
	var stateRecs []logRecord
	if day < st.highestDay {
		status = 409
		respBody = errorJSON("stale_time", "day is earlier than the highest accepted day")
	} else {
		status, respBody, stateRecs = apply()
	}

	idemRec := &idempotencyRecord{
		Caller:       id,
		Key:          key,
		Path:         path,
		Body:         canon,
		Status:       status,
		ResponseBody: json.RawMessage(respBody),
	}

	recs := make([]logRecord, 0, len(stateRecs)+1)
	recs = append(recs, stateRecs...)
	recs = append(recs, logRecordOf("idem", idemRec))

	// One request's state change and its stored response are one log record,
	// so a crash can never replay one without the other.
	batch := logRecordOf("batch", recs)
	line, err := json.Marshal(batch)
	if err != nil {
		st.mu.Unlock()
		fatalPersist(err)
		return
	}
	line = append(line, '\n')

	st.stateSeq++
	seq := st.stateSeq
	st.idempotency[ckey] = idemRec
	st.idemSeq[ckey] = seq
	st.pending = append(st.pending, pendingEntry{seq: seq, line: line})
	st.signalCommitter()
	if err := st.waitSeqLocked(seq); err != nil {
		st.mu.Unlock()
		fatalPersist(err)
		return
	}
	st.mu.Unlock()
	writeRaw(w, status, respBody)
}

func (st *State) handleTokens(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "ops") {
		return
	}
	body, m, he := readObjectBody(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	role, teamID, token, day, err := validateTokenBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	key, he := idempotencyKey(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	canon := canonicalize(body)

	st.runIdempotent(w, c, r.URL.Path, key, canon, day, func() (int, []byte, []logRecord) {
		if teamID != nil {
			if _, ok := st.teams[*teamID]; !ok {
				return 404, errorJSON("not_found", "unknown team"), nil
			}
		}
		if st.tokensHeld[token] {
			return 409, errorJSON("token_taken", "token is or was held by a caller"), nil
		}
		kind := "team"
		tid := ""
		if role != nil {
			kind = *role
		} else {
			tid = *teamID
		}
		rec := st.applyToken(kind, tid, token, day)
		var resp []byte
		if role != nil {
			resp, _ = json.Marshal(tokenEnvelope{tokenResponse{Role: *role, Day: day}})
		} else {
			resp, _ = json.Marshal(tokenEnvelope{tokenResponse{TeamID: *teamID, Day: day}})
		}
		return 200, resp, []logRecord{*rec}
	})
}

func (st *State) handleReleases(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "feed") {
		return
	}
	body, m, he := readObjectBody(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	pkg, ver, day, err := validateReleaseBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	key, he := idempotencyKey(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	canon := canonicalize(body)

	st.runIdempotent(w, c, r.URL.Path, key, canon, day, func() (int, []byte, []logRecord) {
		if _, ok := st.releases[pkg][ver]; ok {
			return 409, errorJSON("already_released", "package and version already released"), nil
		}
		rec := st.applyRelease(pkg, ver, day)
		resp, _ := json.Marshal(releaseEnvelope{releaseResponse{pkg, ver, day}})
		return 201, resp, []logRecord{*rec}
	})
}

func (st *State) handleAdvisories(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "feed") {
		return
	}
	body, m, he := readObjectBody(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	adv, err := validateAdvisoryBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	key, he := idempotencyKey(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	canon := canonicalize(body)

	st.runIdempotent(w, c, r.URL.Path, key, canon, adv.PublishedDay, func() (int, []byte, []logRecord) {
		if _, ok := st.advisories[adv.AdvisoryID]; ok {
			return 409, errorJSON("already_exists", "advisory already exists"), nil
		}
		rec := st.applyAdvisory(adv)
		resp, _ := json.Marshal(advisoryEnvelope{adv})
		return 201, resp, []logRecord{*rec}
	})
}

func (st *State) handleExploited(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "feed") {
		return
	}
	advID := r.PathValue("id")
	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	_, ok := st.advisories[advID]
	st.mu.Unlock()
	if !ok {
		writeError(w, 404, "not_found", "unknown advisory")
		return
	}

	body, m, he := readObjectBody(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	day, err := validateExploitedBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	key, he := idempotencyKey(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	canon := canonicalize(body)

	st.runIdempotent(w, c, r.URL.Path, key, canon, day, func() (int, []byte, []logRecord) {
		adv := st.advisories[advID]
		if adv == nil {
			return 404, errorJSON("not_found", "unknown advisory"), nil
		}
		if adv.ExploitedDay != nil {
			return 409, errorJSON("already_exploited", "advisory already flagged exploited"), nil
		}
		rec := st.applyExploited(advID, day)
		resp, _ := json.Marshal(advisoryEnvelope{adv})
		return 200, resp, []logRecord{*rec}
	})
}

func (st *State) handleGetAdvisory(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "ops") {
		return
	}
	advID := r.PathValue("id")
	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	adv, ok := st.advisories[advID]
	if !ok {
		st.mu.Unlock()
		writeError(w, 404, "not_found", "unknown advisory")
		return
	}
	resp, _ := json.Marshal(advisoryEnvelope{adv})
	st.mu.Unlock()
	writeRaw(w, 200, resp)
}

func (st *State) handleScans(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "scanner") {
		return
	}
	depID := r.PathValue("id")
	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	_, ok := st.deployments[depID]
	st.mu.Unlock()
	if !ok {
		writeError(w, 404, "not_found", "unknown deployment")
		return
	}

	body, m, he := readObjectBody(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	day, packages, err := validateScanBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	key, he := idempotencyKey(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	canon := canonicalize(body)

	st.runIdempotent(w, c, r.URL.Path, key, canon, day, func() (int, []byte, []logRecord) {
		dep := st.deployments[depID]
		if dep == nil {
			return 404, errorJSON("not_found", "unknown deployment"), nil
		}
		for _, p := range packages {
			if _, ok := st.releases[p.Package][p.Version]; !ok {
				return 409, errorJSON("unknown_release", "package and version not released"), nil
			}
		}
		rec := st.applyScan(depID, day, packages)
		resp, _ := json.Marshal(deploymentEnvelope{dep})
		return 200, resp, []logRecord{*rec}
	})
}

func (st *State) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "ops", "team") {
		return
	}
	depID := r.PathValue("id")
	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	dep, ok := st.deployments[depID]
	if !ok {
		st.mu.Unlock()
		writeError(w, 404, "not_found", "unknown deployment")
		return
	}
	if c.kind == "team" && dep.TeamID != c.teamID {
		st.mu.Unlock()
		writeError(w, 404, "not_found", "unknown deployment")
		return
	}
	resp, _ := json.Marshal(deploymentEnvelope{dep})
	st.mu.Unlock()
	writeRaw(w, 200, resp)
}

func (st *State) handleChanges(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "ops") {
		return
	}
	depID := r.PathValue("id")
	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	_, ok := st.deployments[depID]
	st.mu.Unlock()
	if !ok {
		writeError(w, 404, "not_found", "unknown deployment")
		return
	}

	body, m, he := readObjectBody(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	day, crit, windows, err := validateChangeBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	key, he := idempotencyKey(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	canon := canonicalize(body)

	st.runIdempotent(w, c, r.URL.Path, key, canon, day, func() (int, []byte, []logRecord) {
		dep := st.deployments[depID]
		if dep == nil {
			return 404, errorJSON("not_found", "unknown deployment"), nil
		}
		rec := st.applyChange(depID, day, crit, windows)
		resp, _ := json.Marshal(deploymentEnvelope{dep})
		return 200, resp, []logRecord{*rec}
	})
}

func (st *State) handlePlans(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "ops") {
		return
	}
	body, m, he := readObjectBody(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	day, slots, err := validatePlanBody(m)
	if err != nil {
		writeError(w, 422, "validation_failed", err.Error())
		return
	}
	key, he := idempotencyKey(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	canon := canonicalize(body)

	st.runIdempotent(w, c, r.URL.Path, key, canon, day, func() (int, []byte, []logRecord) {
		if _, ok := st.plans[day]; ok {
			return 409, errorJSON("already_planned", "a plan already exists for this day"), nil
		}
		upgrades := st.computePlan(day, slots)
		rec := st.applyPlan(day, slots, upgrades)
		resp, _ := json.Marshal(planEnvelope{planResponse{day, slots, upgrades}})
		return 201, resp, []logRecord{*rec}
	})
}

func (st *State) handleExposures(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "ops", "team") {
		return
	}

	q := r.URL.Query()
	limit := 100
	if vs, ok := q["limit"]; ok {
		n, ok := parseStrictInt(vs[0])
		if !ok || n < 1 || n > 500 {
			writeError(w, 422, "validation_failed", "limit must be an integer from 1 to 500")
			return
		}
		limit = int(n)
	}
	var hasAfter bool
	var afterDep, afterAdv string
	if vs, ok := q["after"]; ok {
		parts := strings.Split(vs[0], "/")
		if len(parts) != 2 || !idRe.MatchString(parts[0]) || !idRe.MatchString(parts[1]) {
			writeError(w, 422, "validation_failed", "after must be two ids joined by /")
			return
		}
		hasAfter = true
		afterDep, afterAdv = parts[0], parts[1]
	}
	var depFilter string
	hasDepFilter := false
	if vs, ok := q["deployment_id"]; ok {
		depFilter = vs[0]
		hasDepFilter = true
	}

	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	if hasDepFilter {
		dep, ok := st.deployments[depFilter]
		if !ok || (c.kind == "team" && dep.TeamID != c.teamID) {
			st.mu.Unlock()
			writeError(w, 404, "not_found", "unknown deployment")
			return
		}
	}

	entries := st.sortedExposureEntries()
	start := 0
	if hasAfter {
		start = sort.Search(len(entries), func(i int) bool {
			e := entries[i].ex
			if e.DeploymentID != afterDep {
				return e.DeploymentID > afterDep
			}
			return e.AdvisoryID > afterAdv
		})
	}
	end := len(entries)
	if hasDepFilter {
		lo := sort.Search(len(entries), func(i int) bool {
			return entries[i].ex.DeploymentID >= depFilter
		})
		hi := sort.Search(len(entries), func(i int) bool {
			return entries[i].ex.DeploymentID > depFilter
		})
		if start < lo {
			start = lo
		}
		end = hi
	}

	out := make([]exposureResponse, 0)
	hasMore := false
	for i := start; i < end; i++ {
		e := entries[i]
		if c.kind == "team" && e.teamID != c.teamID {
			continue
		}
		if len(out) == limit {
			hasMore = true
			break
		}
		out = append(out, st.exposureToResponse(e.ex))
	}
	resp, _ := json.Marshal(exposuresEnvelope{out, hasMore})
	st.mu.Unlock()
	writeRaw(w, 200, resp)
}

func (st *State) exposureToResponse(ex *Exposure) exposureResponse {
	adv := st.advisories[ex.AdvisoryID]
	exploited := adv.ExploitedDay != nil
	overdue := st.highestDay > ex.FixBy
	return exposureResponse{
		DeploymentID: ex.DeploymentID,
		AdvisoryID:   ex.AdvisoryID,
		Package:      ex.Package,
		Version:      ex.Version,
		OpenedDay:    ex.OpenedDay,
		FixBy:        ex.FixBy,
		Exploited:    exploited,
		Overdue:      overdue,
	}
}

func (st *State) handleSummary(w http.ResponseWriter, r *http.Request) {
	c, he := st.authenticate(r)
	if he != nil {
		writeError(w, he.status, he.code, he.message)
		return
	}
	if notAllowed(w, c, "ops") {
		return
	}
	st.mu.Lock()
	if !st.waitDurableOrFatal() {
		return
	}
	if st.summaryCacheDirty {
		day := st.highestDay
		open, overdue, exploitedOpen := 0, 0, 0
		var risk int64
		for _, e := range st.sortedExposureEntries() {
			ex, dep, adv := e.ex, e.dep, e.adv
			open++
			if day > ex.FixBy {
				overdue++
			}
			if adv.ExploitedDay != nil {
				exploitedOpen++
			}
			risk += st.exposureWeight(ex, dep, adv, day)
		}
		st.summaryCache = summaryEnvelope{day, open, overdue, exploitedOpen, risk}
		st.summaryCacheDirty = false
	}
	resp, _ := json.Marshal(st.summaryCache)
	st.mu.Unlock()
	writeRaw(w, 200, resp)
}

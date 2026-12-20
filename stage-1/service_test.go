package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func strPtr(s string) *string { return &s }

func TestVersionValidation(t *testing.T) {
	valid := []string{"0.0.0", "1.0.0", "1.10.0", "0.1.2", "999999999.999999999.999999999", "1.0.0"}
	invalid := []string{"", "1", "1.0", "1.0.0.0", "01.0.0", "1.01.0", "1.0.00", "1.0.0-alpha",
		"1000000000.0.0", "1.0.-1", "a.b.c", "1.0.0 ", " 1.0.0", "1..0", "1.0.0\n", "v1.0.0", "1.0.0+meta"}
	for _, v := range valid {
		if !isValidVersion(v) {
			t.Errorf("expected %q valid", v)
		}
	}
	for _, v := range invalid {
		if isValidVersion(v) {
			t.Errorf("expected %q invalid", v)
		}
	}
}

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.10.0", "1.9.0", 1},
		{"1.9.0", "1.10.0", -1},
		{"2.0.0", "1.999.999", 1},
		{"0.0.1", "0.0.0", 1},
		{"0.0.0", "0.0.1", -1},
		{"10.0.0", "9.999.999", 1},
		{"999999999.999999999.999999999", "999999999.999999999.999999998", 1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestRangeContains(t *testing.T) {
	open := Range{nil, nil}
	if !open.contains("0.0.0") || !open.contains("999.999.999") {
		t.Error("open range should contain everything")
	}

	bounded := Range{strPtr("1.0.0"), strPtr("2.0.0")}
	if !bounded.contains("1.0.0") || !bounded.contains("1.9.9") {
		t.Error("bounded range should contain 1.0.0..1.9.9")
	}
	if bounded.contains("0.9.9") || bounded.contains("2.0.0") {
		t.Error("bounded range should exclude outside versions")
	}

	lower := Range{strPtr("1.0.0"), nil}
	if !lower.contains("1.0.0") || lower.contains("0.9.9") {
		t.Error("lower-bounded range wrong")
	}

	upper := Range{nil, strPtr("2.0.0")}
	if !upper.contains("0.0.0") || upper.contains("2.0.0") {
		t.Error("upper-bounded range wrong")
	}
}

func TestFixBy(t *testing.T) {
	cases := []struct {
		sev, opened, want int
	}{
		{95, 3, 10},
		{90, 3, 10},
		{89, 3, 33},
		{70, 3, 33},
		{69, 3, 93},
		{40, 3, 93},
		{39, 3, 183},
		{0, 3, 183},
	}
	for _, c := range cases {
		if got := fixBy(c.sev, c.opened); got != c.want {
			t.Errorf("fixBy(%d,%d)=%d want %d", c.sev, c.opened, got, c.want)
		}
	}
}

func newTestState() *State {
	return &State{
		teams:        map[string]string{"t1": "tok1", "t2": "tok2"},
		feedToken:    "feed",
		scannerToken: "scan",
		opsToken:     "ops",
		tokensHeld:   map[string]bool{},
		deployments: map[string]*Deployment{
			"d1": {DeploymentID: "d1", TeamID: "t1", Criticality: 5, Windows: []int{0}, Packages: []PackageVersion{}, LastScanDay: nil},
			"d2": {DeploymentID: "d2", TeamID: "t2", Criticality: 1, Windows: []int{0}, Packages: []PackageVersion{}, LastScanDay: nil},
		},
		releases:           map[string]map[string]int{},
		advisories:         map[string]*Advisory{},
		exposures:          map[string]*Exposure{},
		plans:              map[int]*Plan{},
		idempotency:        map[string]*idempotencyRecord{},
		exposureCacheDirty: true,
		summaryCacheDirty:  true,
	}
}

func TestPlannerClosesOldestOutside(t *testing.T) {
	st := newTestState()
	st.applyRelease("libz", "1.0.0", 0)
	st.applyRelease("libz", "1.1.0", 1) // inside range, must be skipped
	st.applyRelease("libz", "2.0.0", 2) // oldest outside range
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A1", Package: "libz",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 100, Likelihood: 100, PublishedDay: 3,
	})
	st.applyScan("d1", 3, []PackageVersion{{"libz", "1.0.0"}})

	got := st.computePlan(7, 5)
	want := []Upgrade{{"d1", "libz", "2.0.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("computePlan = %v want %v", got, want)
	}
}

func TestPlannerSkipsUnclosable(t *testing.T) {
	st := newTestState()
	st.applyRelease("libz", "1.0.0", 0)
	// fixed is null: every version >= 1.0.0 is inside the range.
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A1", Package: "libz",
		Ranges:   []Range{{strPtr("1.0.0"), nil}},
		Severity: 100, Likelihood: 100, PublishedDay: 3,
	})
	st.applyScan("d1", 3, []PackageVersion{{"libz", "1.0.0"}})

	if got := st.computePlan(7, 5); len(got) != 0 {
		t.Errorf("computePlan = %v want empty", got)
	}
}

func TestPlannerRanksByWeight(t *testing.T) {
	st := newTestState()
	st.applyRelease("libz", "1.0.0", 0)
	st.applyRelease("libz", "2.0.0", 2)
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A1", Package: "libz",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 100, Likelihood: 100, PublishedDay: 3,
	})
	st.applyScan("d1", 3, []PackageVersion{{"libz", "1.0.0"}})
	st.applyScan("d2", 3, []PackageVersion{{"libz", "1.0.0"}})

	// d1 criticality 5 (weight 500) beats d2 criticality 1 (weight 100).
	got := st.computePlan(7, 1)
	want := []Upgrade{{"d1", "libz", "2.0.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("computePlan = %v want %v", got, want)
	}
}

func TestWindowIncludes(t *testing.T) {
	w := []int{0, 3}
	if !windowIncludes(w, 7) || !windowIncludes(w, 0) || !windowIncludes(w, 10) {
		t.Error("windowIncludes should match day%7")
	}
	if windowIncludes(w, 1) || windowIncludes(w, 4) {
		t.Error("windowIncludes should reject non-window days")
	}
}

// ---- integration helpers ----

type testServer struct {
	t   *testing.T
	st  *State
	srv *httptest.Server
	dir string
}

func startServer(t *testing.T, dir string) *testServer {
	t.Helper()
	st, err := NewState(dir)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	srv := httptest.NewServer(newMux(st))
	return &testServer{t: t, st: st, srv: srv, dir: dir}
}

func (ts *testServer) stop() {
	ts.srv.Close()
	_ = ts.st.Close()
}

func (ts *testServer) req(method, path, token, key, body string) (int, []byte) {
	ts.t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, ts.srv.URL+path, rdr)
	if err != nil {
		ts.t.Fatalf("NewRequest: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		ts.t.Fatalf("do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (ts *testServer) expect(method, path, token, key, body string, wantStatus int) []byte {
	ts.t.Helper()
	st, b := ts.req(method, path, token, key, body)
	if st != wantStatus {
		ts.t.Fatalf("%s %s: status %d want %d; body=%s", method, path, st, wantStatus, b)
	}
	return b
}

func (ts *testServer) reset(body string) {
	ts.t.Helper()
	ts.expect("POST", "/_test/reset", "", "", body, 204)
}

const fixtureReset = `{
  "teams": [{"team_id": "t1", "token": "team1"}, {"team_id": "t2", "token": "team2"}],
  "deployments": [
    {"deployment_id": "d1", "team_id": "t1", "criticality": 3, "windows": [0, 3]},
    {"deployment_id": "d2", "team_id": "t2", "criticality": 1, "windows": [0]}
  ],
  "feed_token": "feed", "scanner_token": "scanner", "ops_token": "ops"
}`

func decodeMap(t *testing.T, b []byte) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return m
}

func errorCode(t *testing.T, b []byte) string {
	t.Helper()
	m := decodeMap(t, b)
	e, _ := m["error"].(map[string]interface{})
	code, _ := e["code"].(string)
	return code
}

func TestCheckOrderValidationAndStale(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	// token -> permission -> path -> body
	ts.expect("POST", "/releases", "", "k", "{", 401)
	ts.expect("POST", "/releases", "team1", "k", "{", 403)
	ts.expect("POST", "/releases", "feed", "k", "{", 422)
	ts.expect("POST", "/deployments/nope/scans", "scanner", "k", "{", 404)
	ts.expect("POST", "/deployments/nope/changes", "ops", "k", "{", 404)
	ts.expect("POST", "/advisories/nope/exploited", "feed", "k", "{", 404)

	// malformed / non-object bodies and wrong types
	for _, body := range []string{"[]", "null", `"x"`, "1", "{", ""} {
		ts.expect("POST", "/releases", "feed", "k", body, 422)
	}
	badReleases := []string{
		`{"package":"libz","version":"1.0.0","day":1.0}`,
		`{"package":"libz","version":"1.0.0","day":"1"}`,
		`{"package":"libz","version":"1.0.0","day":true}`,
		`{"package":"libz","version":"1.0.0","day":null}`,
		`{"package":"libz","version":"1.0.0","day":-1}`,
		`{"package":"libz","version":"1.0.0","day":0,"extra":1}`,
		`{"package":"libz","version":"1.0","day":0}`,
		`{"package":"libz","version":"v1.0.0","day":0}`,
		`{"package":"libz","version":"1.0.0.0","day":0}`,
		`{"package":"LibZ","version":"1.0.0","day":0}`,
		`{"package":"libz","version":"1.0.0"}`,
	}
	for _, body := range badReleases {
		ts.expect("POST", "/releases", "feed", "k", body, 422)
	}

	// missing / bad idempotency key
	ts.expect("POST", "/releases", "feed", "", `{"package":"libz","version":"1.0.0","day":0}`, 422)
	ts.expect("POST", "/releases", "feed", strings.Repeat("x", 201), `{"package":"libz","version":"1.0.0","day":0}`, 422)
	ts.expect("POST", "/releases", "feed", strings.Repeat("x", 200), `{"package":"libz","version":"1.0.0","day":0}`, 201)

	// nested unknown fields / bad ranges
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":null,"fixed":null,"x":1}],"severity":50,"likelihood":10,"day":0}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":null}],"severity":50,"likelihood":10,"day":0}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"2.0.0","fixed":"1.0.0"}],"severity":50,"likelihood":10,"day":0}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.0.0"}],"severity":50,"likelihood":10,"day":0}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[],"severity":50,"likelihood":10,"day":0}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":null,"fixed":null}],"severity":101,"likelihood":10,"day":0}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":null,"fixed":900001}],"severity":50,"likelihood":10,"day":0}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":null,"fixed":null}],"severity":50,"likelihood":10,"day":0,"extra":1}`, 422)
	ts.expect("POST", "/advisories", "feed", "a1", `{"advisory_id":"A1","package":"libz","ranges":[{"introduced":null,"fixed":null}],"severity":50,"likelihood":10,"day":0}`, 201)

	// scans: nested unknown fields, duplicate package, wrong types
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":0,"packages":[{"package":"libz","version":"1.0.0","x":1}]}`, 422)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":0,"packages":[{"package":"libz","version":"1.0.0"},{"package":"libz","version":"1.0.0"}]}`, 422)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":0,"packages":[{"package":"libz","version":"1.0"}]}`, 422)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":0,"packages":{}}`, 422)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":0,"packages":[{"package":"other","version":"1.0.0"}]}`, 409)

	// changes: bad fields
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0}`, 422)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0,"criticality":null}`, 422)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0,"criticality":6}`, 422)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0,"windows":[]}`, 422)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0,"windows":[1,1]}`, 422)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0,"windows":[7]}`, 422)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0,"windows":[true]}`, 422)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":0,"windows":[1],"extra":1}`, 422)

	// plans: bad slots/day
	ts.expect("POST", "/plans", "ops", "p1", `{"day":0,"slots":1001}`, 422)
	ts.expect("POST", "/plans", "ops", "p1", `{"day":0,"slots":-1}`, 422)
	ts.expect("POST", "/plans", "ops", "p1", `{"day":0,"slots":"1"}`, 422)
	ts.expect("POST", "/plans", "ops", "p1", `{"slots":0}`, 422)
	ts.expect("POST", "/plans", "ops", "p1", `{"day":0,"slots":0,"extra":1}`, 422)

	// idempotency replay / reuse / stale / highest day
	r1 := ts.expect("POST", "/releases", "feed", "k1", `{"package":"alpha","version":"1.0.0","day":5}`, 201)
	// replay with reordered keys and whitespace still matches canonical body
	r1b := ts.expect("POST", "/releases", "feed", "k1", `{ "day": 5, "version": "1.0.0", "package": "alpha" }`, 201)
	if !bytes.Equal(r1, r1b) {
		t.Errorf("replay not byte-identical: %s vs %s", r1, r1b)
	}
	// different body -> reuse, wins over stale
	ts.expect("POST", "/releases", "feed", "k1", `{"package":"alpha","version":"1.0.1","day":4}`, 409)
	// stale refusal is stored and replayed
	stale1 := ts.expect("POST", "/releases", "feed", "k2", `{"package":"alpha","version":"1.0.1","day":4}`, 409)
	if errorCode(t, stale1) != "stale_time" {
		t.Errorf("want stale_time, got %s", stale1)
	}
	stale2 := ts.expect("POST", "/releases", "feed", "k2", `{"package":"alpha","version":"1.0.1","day":4}`, 409)
	if !bytes.Equal(stale1, stale2) {
		t.Errorf("stale replay not identical")
	}
	// state refusal with higher day must not raise highest day
	dup := ts.expect("POST", "/releases", "feed", "k3", `{"package":"alpha","version":"1.0.0","day":8}`, 409)
	if errorCode(t, dup) != "already_released" {
		t.Errorf("want already_released, got %s", dup)
	}
	sum := decodeMap(t, ts.expect("GET", "/summary", "ops", "", "", 200))
	if sum["day"].(float64) != 5 {
		t.Errorf("highest day rose on refusal: %v", sum["day"])
	}
	// state refusal replay stored
	dup2 := ts.expect("POST", "/releases", "feed", "k3", `{"package":"alpha","version":"1.0.0","day":8}`, 409)
	if !bytes.Equal(dup, dup2) {
		t.Errorf("state refusal replay not identical")
	}
	// advance day, stored stale replay still returns its response
	ts.expect("POST", "/releases", "feed", "k4", `{"package":"beta","version":"1.0.0","day":6}`, 201)
	stale3 := ts.expect("POST", "/releases", "feed", "k2", `{"package":"alpha","version":"1.0.1","day":4}`, 409)
	if !bytes.Equal(stale1, stale3) {
		t.Errorf("stale replay after day advance not identical")
	}
}

func TestIdempotencyCallerScopeAndTokenRotation(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	// missing token matches nothing even on fresh state; held tokens known
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":0}`, 201)
	// same key from scanner is independent (will be 403 before idempotency)
	ts.expect("POST", "/releases", "scanner", "r1", `{"package":"libz","version":"1.0.0","day":0}`, 403)

	// rotate feed token; key is scoped to caller, survives rotation, replay before stale
	body := ts.expect("POST", "/tokens", "ops", "tok1", `{"role":"feed","token":"feed2","day":1}`, 200)
	m := decodeMap(t, body)
	tokObj := m["token"].(map[string]interface{})
	if tokObj["role"] != "feed" || tokObj["day"].(float64) != 1 || len(tokObj) != 2 {
		t.Errorf("bad token response: %s", body)
	}
	if strings.Contains(string(body), `"token":"`) {
		t.Errorf("response repeats token: %s", body)
	}
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":0}`, 401)
	replay := ts.expect("POST", "/releases", "feed2", "r1", `{"package":"libz","version":"1.0.0","day":0}`, 201)
	if decodeMap(t, replay)["release"].(map[string]interface{})["version"] != "1.0.0" {
		t.Errorf("bad replay: %s", replay)
	}
	ts.expect("POST", "/plans", "ops", "p1", `{"day":2,"slots":0}`, 201)
	ts.expect("POST", "/plans", "ops", "p1", `{"day":2,"slots":1}`, 409) // reuse beats stale? day2 current; still reuse
}

func TestTokens(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	ts.expect("POST", "/tokens", "ops", "t1", `{"role":"nope","token":"x","day":0}`, 422)
	ts.expect("POST", "/tokens", "ops", "t2", `{"role":"feed","team_id":"t1","token":"x","day":0}`, 422)
	ts.expect("POST", "/tokens", "ops", "t3", `{"token":"x","day":0}`, 422)
	ts.expect("POST", "/tokens", "ops", "t4", `{"role":"feed","token":"x","day":0,"extra":1}`, 422)
	ts.expect("POST", "/tokens", "ops", "t5", `{"role":"feed","token":"","day":0}`, 422)
	ts.expect("POST", "/tokens", "ops", "t6", `{"team_id":"nope","token":"x","day":0}`, 404)
	ts.expect("POST", "/tokens", "feed", "t7", `{"role":"feed","token":"x","day":0}`, 403)

	ts.expect("POST", "/tokens", "ops", "t8", `{"role":"feed","token":"feed","day":0}`, 409)     // reset token
	ts.expect("POST", "/tokens", "ops", "t9", `{"team_id":"t1","token":"team1","day":0}`, 409)   // reset team token
	ts.expect("POST", "/tokens", "ops", "t10", `{"role":"scanner","token":"feed","day":0}`, 409) // held by another role

	// team token rotation
	b := ts.expect("POST", "/tokens", "ops", "t11", `{"team_id":"t1","token":"team1b","day":1}`, 200)
	tm := decodeMap(t, b)["token"].(map[string]interface{})
	if tm["team_id"] != "t1" || tm["day"].(float64) != 1 || len(tm) != 2 {
		t.Errorf("bad team token response: %s", b)
	}
	ts.expect("GET", "/deployments/d1", "team1", "", "", 401)
	ts.expect("GET", "/deployments/d1", "team1b", "", "", 200)
	ts.expect("GET", "/deployments/d2", "team1b", "", "", 404)
	// rotating back to an old token is token_taken
	ts.expect("POST", "/tokens", "ops", "t12", `{"team_id":"t1","token":"team1","day":2}`, 409)
	// rotate ops token
	b2 := ts.expect("POST", "/tokens", "ops", "t13", `{"role":"ops","token":"ops2","day":2}`, 422)
	_ = b2
	// ops cannot be issued via /tokens (role is feed|scanner or team_id)
	ts.expect("POST", "/tokens", "ops", "t14", `{"role":"scanner","token":"scan2","day":2}`, 200)
	ts.expect("POST", "/releases", "scan2", "r", `{"package":"x","version":"1.0.0","day":2}`, 403)
	ts.expect("POST", "/releases", "scanner", "r", `{"package":"x","version":"1.0.0","day":2}`, 401)
	ts.expect("GET", "/summary", "ops", "", "", 200)
}

func TestExposuresLifecycleAndSummary(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	for _, r := range []struct {
		pkg, ver string
		day      int
	}{
		{"libz", "1.0.0", 0}, {"libz", "1.1.0", 1}, {"libz", "1.5.0", 2}, {"libz", "2.0.0", 3},
	} {
		ts.expect("POST", "/releases", "feed", "r"+r.ver,
			fmt.Sprintf(`{"package":%q,"version":%q,"day":%d}`, r.pkg, r.ver, r.day), 201)
	}
	ts.expect("POST", "/advisories", "feed", "a1",
		`{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"2.0.0"}],"severity":75,"likelihood":100,"day":3}`, 201)

	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":4,"packages":[{"package":"libz","version":"1.0.0"}]}`, 200)
	exp := func() []map[string]interface{} {
		m := decodeMap(t, ts.expect("GET", "/exposures", "ops", "", "", 200))
		arr := m["exposures"].([]interface{})
		out := make([]map[string]interface{}, len(arr))
		for i, v := range arr {
			out[i] = v.(map[string]interface{})
		}
		return out
	}
	e := exp()
	if len(e) != 1 || e[0]["deployment_id"] != "d1" || e[0]["advisory_id"] != "A1" ||
		e[0]["version"] != "1.0.0" || e[0]["opened_day"].(float64) != 4 || e[0]["fix_by"].(float64) != 34 ||
		e[0]["exploited"] != false || e[0]["overdue"] != false {
		t.Fatalf("bad exposure: %v", e)
	}

	// rescan vulnerable->vulnerable keeps same exposure opened_day/fix_by, updates version
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s2", `{"day":5,"packages":[{"package":"libz","version":"1.1.0"}]}`, 200)
	e = exp()
	if len(e) != 1 || e[0]["version"] != "1.1.0" || e[0]["opened_day"].(float64) != 4 || e[0]["fix_by"].(float64) != 34 {
		t.Fatalf("rescan changed exposure wrongly: %v", e)
	}

	// closing then reopening later is a new exposure
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s3", `{"day":6,"packages":[{"package":"libz","version":"2.0.0"}]}`, 200)
	if len(exp()) != 0 {
		t.Fatalf("exposure did not close")
	}
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s4", `{"day":7,"packages":[{"package":"libz","version":"1.5.0"}]}`, 200)
	e = exp()
	if len(e) != 1 || e[0]["opened_day"].(float64) != 7 || e[0]["fix_by"].(float64) != 37 {
		t.Fatalf("reopened exposure wrong: %v", e)
	}

	// advisory publication opens exposure on advisory's day
	ts.expect("POST", "/deployments/d2/scans", "scanner", "s5", `{"day":8,"packages":[{"package":"libz","version":"1.0.0"}]}`, 200)
	if len(exp()) != 2 {
		t.Fatalf("expected d2/A1 exposure from earlier advisory")
	}
	ts.expect("POST", "/advisories", "feed", "a2",
		`{"advisory_id":"A2","package":"libz","ranges":[{"introduced":null,"fixed":"1.5.0"}],"severity":95,"likelihood":50,"day":9}`, 201)
	e = exp()
	if len(e) != 3 {
		t.Fatalf("publication did not open exposure: %v", e)
	}
	// sorted d1/A1, d2/A1, d2/A2
	if e[0]["deployment_id"] != "d1" || e[1]["advisory_id"] != "A1" || e[2]["advisory_id"] != "A2" ||
		e[2]["opened_day"].(float64) != 9 || e[2]["fix_by"].(float64) != 16 {
		t.Fatalf("bad publication exposure: %v", e)
	}

	ts.expect("POST", "/advisories/A1/exploited", "feed", "x1", `{"day":10}`, 200)
	ts.expect("POST", "/advisories/A1/exploited", "feed", "x2", `{"day":10}`, 409)
	ts.expect("GET", "/advisories/A1", "ops", "", "", 200)
	ts.expect("GET", "/advisories/A1", "team1", "", "", 403)
	ts.expect("GET", "/advisories/nope", "ops", "", "", 404)

	sum := decodeMap(t, ts.expect("GET", "/summary", "ops", "", "", 200))
	// risk: d1/A1 3*75*10=2250, d2/A1 1*75*10=750, d2/A2 1*95=95 -> 3095
	if sum["day"].(float64) != 10 || sum["open_exposures"].(float64) != 3 ||
		sum["overdue"].(float64) != 0 || sum["exploited_open"].(float64) != 2 ||
		sum["risk"].(float64) != 3095 {
		t.Fatalf("bad summary: %v", sum)
	}
	// advance day past d2/A2 fix_by 16
	ts.expect("POST", "/releases", "feed", "rday", `{"package":"memo","version":"0.1.0","day":20}`, 201)
	sum = decodeMap(t, ts.expect("GET", "/summary", "ops", "", "", 200))
	if sum["day"].(float64) != 20 || sum["overdue"].(float64) != 1 || sum["risk"].(float64) != 3475 {
		t.Fatalf("bad overdue summary: %v", sum)
	}
	e = exp()
	if e[2]["overdue"] != true || e[0]["overdue"] != false {
		t.Fatalf("bad overdue flags: %v", e)
	}
}

func TestExposuresListing(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(`{
      "teams":[{"team_id":"t1","token":"team1"},{"team_id":"t2","token":"team2"}],
      "deployments":[
        {"deployment_id":"d1","team_id":"t1","criticality":1,"windows":[0]},
        {"deployment_id":"d2","team_id":"t1","criticality":1,"windows":[0]},
        {"deployment_id":"d3","team_id":"t2","criticality":1,"windows":[0]}
      ],
      "feed_token":"feed","scanner_token":"scanner","ops_token":"ops"}`)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"pkg","version":"1.0.0","day":0}`, 201)
	for _, id := range []string{"A1", "A2", "A3"} {
		ts.expect("POST", "/advisories", "feed", "adv"+id,
			fmt.Sprintf(`{"advisory_id":%q,"package":"pkg","ranges":[{"introduced":"1.0.0","fixed":null}],"severity":50,"likelihood":10,"day":0}`, id), 201)
	}
	day := 1
	for _, dep := range []string{"d1", "d2", "d3"} {
		ts.expect("POST", "/deployments/"+dep+"/scans", "scanner", "scan"+dep,
			fmt.Sprintf(`{"day":%d,"packages":[{"package":"pkg","version":"1.0.0"}]}`, day), 200)
		day++
	}
	ids := func(body []byte) ([]string, bool) {
		m := decodeMap(t, body)
		var out []string
		for _, v := range m["exposures"].([]interface{}) {
			e := v.(map[string]interface{})
			out = append(out, e["deployment_id"].(string)+"/"+e["advisory_id"].(string))
		}
		return out, m["has_more"].(bool)
	}
	got, more := ids(ts.expect("GET", "/exposures?limit=2", "ops", "", "", 200))
	if !reflect.DeepEqual(got, []string{"d1/A1", "d1/A2"}) || !more {
		t.Fatalf("page1 got %v more=%v", got, more)
	}
	got, more = ids(ts.expect("GET", "/exposures?after=d1/A2&limit=2", "ops", "", "", 200))
	if !reflect.DeepEqual(got, []string{"d1/A3", "d2/A1"}) || !more {
		t.Fatalf("page2 got %v more=%v", got, more)
	}
	// nonexistent position between d1/A3 and d2/A1
	got, more = ids(ts.expect("GET", "/exposures?after=d1/A4&limit=2", "ops", "", "", 200))
	if !reflect.DeepEqual(got, []string{"d2/A1", "d2/A2"}) || !more {
		t.Fatalf("after nonexistent got %v more=%v", got, more)
	}
	got, more = ids(ts.expect("GET", "/exposures?after=d2/A2&limit=100", "ops", "", "", 200))
	if !reflect.DeepEqual(got, []string{"d2/A3", "d3/A1", "d3/A2", "d3/A3"}) || more {
		t.Fatalf("tail got %v more=%v", got, more)
	}
	got, more = ids(ts.expect("GET", "/exposures?after=d4/A1", "ops", "", "", 200))
	if len(got) != 0 || more {
		t.Fatalf("beyond got %v more=%v", got, more)
	}
	got, _ = ids(ts.expect("GET", "/exposures", "team1", "", "", 200))
	if len(got) != 6 || got[0] != "d1/A1" || got[5] != "d2/A3" {
		t.Fatalf("team1 listing wrong: %v", got)
	}
	got, _ = ids(ts.expect("GET", "/exposures", "team2", "", "", 200))
	if !reflect.DeepEqual(got, []string{"d3/A1", "d3/A2", "d3/A3"}) {
		t.Fatalf("team2 listing wrong: %v", got)
	}
	got, _ = ids(ts.expect("GET", "/exposures?deployment_id=d2", "ops", "", "", 200))
	if len(got) != 3 || got[0] != "d2/A1" {
		t.Fatalf("deployment filter wrong: %v", got)
	}
	ts.expect("GET", "/exposures?deployment_id=d2", "team1", "", "", 200)
	ts.expect("GET", "/exposures?deployment_id=d1", "team2", "", "", 404)
	ts.expect("GET", "/exposures?deployment_id=nope", "ops", "", "", 404)
	ts.expect("GET", "/exposures?deployment_id=", "ops", "", "", 404)
	for _, q := range []string{"limit=0", "limit=501", "limit=abc", "limit=+1", "after=bad", "after=a/b/c", "after=d1/A1/"} {
		ts.expect("GET", "/exposures?"+q, "ops", "", "", 422)
	}
	ts.expect("GET", "/exposures", "feed", "", "", 403)
	ts.expect("GET", "/exposures", "", "", "", 401)
}

func TestChangesAndWeights(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"pkg","version":"1.0.0","day":0}`, 201)
	ts.expect("POST", "/releases", "feed", "r2", `{"package":"pkg","version":"2.0.0","day":0}`, 201)
	ts.expect("POST", "/advisories", "feed", "a1",
		`{"advisory_id":"A1","package":"pkg","ranges":[{"introduced":"1.0.0","fixed":"2.0.0"}],"severity":50,"likelihood":10,"day":1}`, 201)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":2,"packages":[{"package":"pkg","version":"1.0.0"}]}`, 200)
	// fix_by = 2 + 90 = 92

	ch := ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":3,"criticality":5,"windows":[1]}`, 200)
	dep := decodeMap(t, ch)["deployment"].(map[string]interface{})
	if dep["criticality"].(float64) != 5 || !reflect.DeepEqual(dep["windows"], []interface{}{float64(1)}) {
		t.Fatalf("bad change response: %s", ch)
	}
	ex := decodeMap(t, ts.expect("GET", "/exposures", "ops", "", "", 200))["exposures"].([]interface{})[0].(map[string]interface{})
	if ex["opened_day"].(float64) != 2 || ex["fix_by"].(float64) != 92 {
		t.Fatalf("change moved fix_by: %v", ex)
	}
	sum := decodeMap(t, ts.expect("GET", "/summary", "ops", "", "", 200))
	if sum["risk"].(float64) != 250 { // 5*50
		t.Fatalf("summary did not use new criticality: %v", sum)
	}
	// day 7 is window 0, excluded by new windows [1]
	p := decodeMap(t, ts.expect("POST", "/plans", "ops", "p1", `{"day":7,"slots":5}`, 201))["plan"].(map[string]interface{})
	if len(p["upgrades"].([]interface{})) != 0 {
		t.Fatalf("plan used old windows: %v", p)
	}
	// day 8 is window 1, included
	p = decodeMap(t, ts.expect("POST", "/plans", "ops", "p2", `{"day":8,"slots":5}`, 201))["plan"].(map[string]interface{})
	ups := p["upgrades"].([]interface{})
	if len(ups) != 1 || ups[0].(map[string]interface{})["version"] != "2.0.0" {
		t.Fatalf("plan did not use new windows: %v", p)
	}
	// criticality-only change, fix_by stays
	ts.expect("POST", "/deployments/d1/changes", "ops", "c2", `{"day":9,"criticality":1}`, 200)
	ex = decodeMap(t, ts.expect("GET", "/exposures", "ops", "", "", 200))["exposures"].([]interface{})[0].(map[string]interface{})
	if ex["fix_by"].(float64) != 92 {
		t.Fatalf("fix_by moved: %v", ex)
	}
	sum = decodeMap(t, ts.expect("GET", "/summary", "ops", "", "", 200))
	if sum["risk"].(float64) != 50 {
		t.Fatalf("summary not updated: %v", sum)
	}
}

func TestPlansImprovedAndReplay(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)
	for _, v := range []string{"1.0.0", "1.1.0", "1.5.0", "2.0.0"} {
		ts.expect("POST", "/releases", "feed", "r"+v, fmt.Sprintf(`{"package":"libz","version":%q,"day":0}`, v), 201)
	}
	ts.expect("POST", "/advisories", "feed", "a1",
		`{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"2.0.0"}],"severity":75,"likelihood":10,"day":1}`, 201)
	ts.expect("POST", "/advisories", "feed", "a2",
		`{"advisory_id":"A2","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"1.5.0"}],"severity":90,"likelihood":10,"day":1}`, 201)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":2,"packages":[{"package":"libz","version":"1.0.0"}]}`, 200)

	// A2 alone has higher today weight (3*90 > 3*75), but 1.5.0 closes only
	// A2 while 2.0.0 closes both A1 and A2. The improved planner maximizes
	// total closed weight for the pair and picks 2.0.0.
	plan := ts.expect("POST", "/plans", "ops", "p1", `{"day":7,"slots":1}`, 201)
	pm := decodeMap(t, plan)["plan"].(map[string]interface{})
	ups := pm["upgrades"].([]interface{})
	want := map[string]interface{}{"deployment_id": "d1", "package": "libz", "version": "2.0.0"}
	if len(ups) != 1 || !reflect.DeepEqual(ups[0], want) {
		t.Fatalf("plan wrong: %s", plan)
	}
	// already planned
	ap := ts.expect("POST", "/plans", "ops", "p2", `{"day":7,"slots":1}`, 409)
	if errorCode(t, ap) != "already_planned" {
		t.Fatalf("want already_planned: %s", ap)
	}
	// slots 0 yields zero upgrades
	z := ts.expect("POST", "/plans", "ops", "p3", `{"day":8,"slots":0}`, 201)
	if !bytes.Contains(z, []byte(`"upgrades":[]`)) {
		t.Fatalf("slots=0 plan: %s", z)
	}
	// replay returns original plan even after state changes
	plan2 := ts.expect("POST", "/plans", "ops", "p4", `{"day":9,"slots":2}`, 201)
	ts.expect("POST", "/releases", "feed", "r3", `{"package":"libz","version":"3.0.0","day":10}`, 201)
	ts.expect("POST", "/deployments/d2/scans", "scanner", "s2", `{"day":11,"packages":[{"package":"libz","version":"1.0.0"}]}`, 200)
	plan2b := ts.expect("POST", "/plans", "ops", "p4", `{"day":9,"slots":2}`, 201)
	if !bytes.Equal(plan2, plan2b) {
		t.Fatalf("plan replay changed")
	}
}

func TestDurabilityRestartAndTruncatedLog(t *testing.T) {
	dir := t.TempDir()
	ts := startServer(t, dir)
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":2}`, 201)
	ts.expect("POST", "/releases", "feed", "r2", `{"package":"libz","version":"2.0.0","day":2}`, 201)
	ts.expect("POST", "/advisories", "feed", "a1",
		`{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"2.0.0"}],"severity":95,"likelihood":10,"day":3}`, 201)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":4,"packages":[{"package":"libz","version":"1.0.0"}]}`, 200)
	relResp := ts.expect("POST", "/releases", "feed", "r3", `{"package":"memo","version":"1.0.0","day":5}`, 201)
	planResp := ts.expect("POST", "/plans", "ops", "p1", `{"day":7,"slots":1}`, 201)
	before := ts.expect("GET", "/summary", "ops", "", "", 200)
	ts.stop()

	// simulate a crash mid-append: partial trailing line
	logPath := filepath.Join(dir, logFileName)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"type":"release","data":{"package":"br`); err != nil {
		t.Fatal(err)
	}
	f.Close()

	ts2 := startServer(t, dir)
	defer ts2.stop()
	after := ts2.expect("GET", "/summary", "ops", "", "", 200)
	if !bytes.Equal(before, after) {
		t.Fatalf("state changed after restart: %s vs %s", before, after)
	}
	// idempotent replays survive, byte-identical, even though days are stale now
	rr := ts2.expect("POST", "/releases", "feed", "r3", `{"package":"memo","version":"1.0.0","day":5}`, 201)
	if !bytes.Equal(relResp, rr) {
		t.Fatalf("release replay changed: %s vs %s", relResp, rr)
	}
	pr := ts2.expect("POST", "/plans", "ops", "p1", `{"day":7,"slots":1}`, 201)
	if !bytes.Equal(planResp, pr) {
		t.Fatalf("plan replay changed: %s vs %s", planResp, pr)
	}
	// truncated tail was cleaned: new writes and another restart work
	ts2.expect("POST", "/releases", "feed", "r4", `{"package":"memo","version":"1.0.1","day":8}`, 201)
	ts2.stop()
	ts3 := startServer(t, dir)
	defer ts3.stop()
	ts3.expect("GET", "/health", "", "", "", 200)
	if got := decodeMap(t, ts3.expect("GET", "/summary", "ops", "", "", 200)); got["day"].(float64) != 8 {
		t.Fatalf("state lost: %v", got)
	}
}

func TestExportImport(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":1}`, 201)
	ts.expect("POST", "/releases", "feed", "r2", `{"package":"libz","version":"2.0.0","day":1}`, 201)
	ts.expect("POST", "/advisories", "feed", "a1",
		`{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"2.0.0"}],"severity":95,"likelihood":10,"day":2}`, 201)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":3,"packages":[{"package":"libz","version":"1.0.0"}]}`, 200)
	ts.expect("POST", "/deployments/d1/changes", "ops", "c1", `{"day":4,"criticality":5}`, 200)
	ts.expect("POST", "/plans", "ops", "p1", `{"day":5,"slots":1}`, 201)
	ts.expect("POST", "/tokens", "ops", "t1", `{"team_id":"t1","token":"team1b","day":5}`, 200)
	relReplay := ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":1}`, 201)
	doc := ts.expect("GET", "/_test/export", "", "", "", 200)

	// tampered documents are rejected and change nothing
	ts2 := startServer(t, t.TempDir())
	defer ts2.stop()
	ts2.reset(fixtureReset)
	base := ts2.expect("GET", "/summary", "ops", "", "", 200)

	badDocs := [][]byte{
		[]byte(`null`),
		[]byte(`[]`),
		[]byte(`{}`),
		[]byte(`{"format":"exposure-export-v1","checksum":"x","content":{}}`),
	}
	var dm map[string]json.RawMessage
	if err := json.Unmarshal(doc, &dm); err != nil {
		t.Fatal(err)
	}
	// change content without updating checksum
	var content map[string]json.RawMessage
	if err := json.Unmarshal(dm["content"], &content); err != nil {
		t.Fatal(err)
	}
	content["highest_day"] = json.RawMessage(`99`)
	newContent, _ := json.Marshal(content)
	dm2 := map[string]json.RawMessage{"format": dm["format"], "checksum": dm["checksum"], "content": newContent}
	b2, _ := json.Marshal(dm2)
	badDocs = append(badDocs, b2)

	// unknown field inside content with recomputed checksum still rejected
	content["highest_day"] = json.RawMessage(`5`)
	content["extra"] = json.RawMessage(`1`)
	badContent, _ := json.Marshal(content)
	sum, _ := contentChecksum(badContent)
	dm3 := map[string]json.RawMessage{"format": dm["format"], "checksum": json.RawMessage(`"` + sum + `"`), "content": badContent}
	b3, _ := json.Marshal(dm3)
	badDocs = append(badDocs, b3)

	for i, b := range badDocs {
		st, resp := ts2.req("POST", "/_test/import", "", "", string(b))
		if st != 422 || errorCode(t, resp) != "validation_failed" {
			t.Fatalf("bad doc %d: status %d body %s", i, st, resp)
		}
	}
	afterBad := ts2.expect("GET", "/summary", "ops", "", "", 200)
	if !bytes.Equal(base, afterBad) {
		t.Fatalf("bad import changed state: %s vs %s", base, afterBad)
	}

	// valid import restores everything
	ts2.expect("POST", "/_test/import", "", "", string(doc), 204)
	if got := ts2.expect("GET", "/summary", "ops", "", "", 200); !bytes.Equal(got, ts.expect("GET", "/summary", "ops", "", "", 200)) {
		t.Fatalf("summary differs after import")
	}
	if got := ts2.expect("GET", "/exposures", "ops", "", "", 200); !bytes.Equal(got, ts.expect("GET", "/exposures", "ops", "", "", 200)) {
		t.Fatalf("exposures differ after import")
	}
	// idempotent replay after import
	rr := ts2.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":1}`, 201)
	if !bytes.Equal(relReplay, rr) {
		t.Fatalf("replay after import changed: %s vs %s", relReplay, rr)
	}
	// token history survived
	ts2.expect("GET", "/deployments/d1", "team1", "", "", 401)
	ts2.expect("GET", "/deployments/d1", "team1b", "", "", 200)
	ts2.expect("POST", "/tokens", "ops", "tt", `{"team_id":"t1","token":"team1","day":6}`, 409)
}

func TestConcurrentRequests(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r0", `{"package":"pkg","version":"1.0.0","day":0}`, 201)
	ts.expect("POST", "/advisories", "feed", "a0",
		`{"advisory_id":"A1","package":"pkg","ranges":[{"introduced":"1.0.0","fixed":null}],"severity":50,"likelihood":10,"day":0}`, 201)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s0", `{"day":1,"packages":[{"package":"pkg","version":"1.0.0"}]}`, 200)

	var wg sync.WaitGroup
	errs := make(chan string, 200)
	start := time.Now()
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 5 {
			case 0, 1:
				st, b := ts.req("GET", "/summary", "ops", "", "")
				if st != 200 {
					errs <- fmt.Sprintf("summary %d %s", st, b)
				}
			case 2:
				st, b := ts.req("GET", "/exposures?limit=10", "ops", "", "")
				if st != 200 {
					errs <- fmt.Sprintf("exposures %d %s", st, b)
				}
			default:
				pkg := fmt.Sprintf("p%02d", i)
				body := fmt.Sprintf(`{"package":%q,"version":"1.0.0","day":2}`, pkg)
				st, b := ts.req("POST", "/releases", "feed", fmt.Sprintf("c%d", i), body)
				if st != 201 {
					errs <- fmt.Sprintf("release %d %s", st, b)
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("concurrent batch too slow: %v", elapsed)
	}
}

func TestIntegerOverflowBoundAndExactArithmetic(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	// create an advisory so /exploited path check passes and body is validated
	ts.expect("POST", "/advisories", "feed", "a0",
		`{"advisory_id":"A0","package":"pkg","ranges":[{"introduced":"0.0.0","fixed":null}],"severity":50,"likelihood":10,"day":0}`, 201)

	// Days above the int64 fix-by bound are refused; values beyond int64 do not parse.
	bad := int64(maxDay) + 1
	badS := fmt.Sprintf("%d", bad)
	for _, ds := range []string{badS, "9223372036854775807", "9223372036854775808", "-1", "1.0", `"1"`} {
		ts.expect("POST", "/releases", "feed", "b1-"+ds,
			fmt.Sprintf(`{"package":"libz","version":"1.0.0","day":%s}`, ds), 422)
		ts.expect("POST", "/advisories", "feed", "b2-"+ds,
			fmt.Sprintf(`{"advisory_id":"A1","package":"libz","ranges":[{"introduced":null,"fixed":null}],"severity":50,"likelihood":10,"day":%s}`, ds), 422)
		ts.expect("POST", "/deployments/d1/scans", "scanner", "b3-"+ds,
			fmt.Sprintf(`{"day":%s,"packages":[]}`, ds), 422)
		ts.expect("POST", "/deployments/d1/changes", "ops", "b4-"+ds,
			fmt.Sprintf(`{"day":%s,"criticality":2}`, ds), 422)
		ts.expect("POST", "/advisories/A0/exploited", "feed", "b5-"+ds,
			fmt.Sprintf(`{"day":%s}`, ds), 422)
		ts.expect("POST", "/tokens", "ops", "b6-"+ds,
			fmt.Sprintf(`{"role":"feed","token":"x","day":%s}`, ds), 422)
		ts.expect("POST", "/plans", "ops", "b7-"+ds,
			fmt.Sprintf(`{"day":%s,"slots":1}`, ds), 422)
	}

	// Days above the old undocumented 2^53 cap are accepted and exact.
	capS := fmt.Sprintf("%d", int64(1)<<53)
	capPlusS := fmt.Sprintf("%d", int64(1)<<53+1)
	ts.expect("POST", "/releases", "feed", "large1",
		fmt.Sprintf(`{"package":"big","version":"1.0.0","day":%s}`, capS), 201)
	ts.expect("POST", "/releases", "feed", "large2",
		fmt.Sprintf(`{"package":"big","version":"2.0.0","day":%s}`, capPlusS), 201)
	largeSum := ts.expect("GET", "/summary", "ops", "", "", 200)
	if !bytes.Contains(largeSum, []byte(fmt.Sprintf(`"day":%d`, int64(1)<<53+1))) {
		t.Fatalf("large day not exact: %s", largeSum)
	}

	// Largest accepted day must not wrap fix_by or weights. The low-severity
	// advisory uses the +180 band, which reaches exactly MaxInt64.
	maxS := fmt.Sprintf("%d", int64(maxDay))
	ts.expect("POST", "/releases", "feed", "m1",
		fmt.Sprintf(`{"package":"libz","version":"1.0.0","day":%s}`, maxS), 201)
	ts.expect("POST", "/releases", "feed", "m2",
		fmt.Sprintf(`{"package":"libz","version":"2.0.0","day":%s}`, maxS), 201)
	ts.expect("POST", "/advisories", "feed", "m3",
		fmt.Sprintf(`{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"2.0.0"}],"severity":39,"likelihood":10,"day":%s}`, maxS), 201)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "m4",
		fmt.Sprintf(`{"day":%s,"packages":[{"package":"libz","version":"1.0.0"}]}`, maxS), 200)
	expBody := ts.expect("GET", "/exposures", "ops", "", "", 200)
	wantFix := fmt.Sprintf(`"fix_by":%d`, int64(maxDay)+180)
	wantOpen := fmt.Sprintf(`"opened_day":%d`, int64(maxDay))
	if !bytes.Contains(expBody, []byte(wantFix)) || !bytes.Contains(expBody, []byte(wantOpen)) {
		t.Fatalf("overflowed exposure fields: %s", expBody)
	}
	sum := ts.expect("GET", "/summary", "ops", "", "", 200)
	// risk = criticality 3 * severity 39 = 117, not overdue yet on opened day
	if !bytes.Contains(sum, []byte(`"risk":117`)) {
		t.Fatalf("unexpected summary risk: %s", sum)
	}

	// fixBy boundaries stay exact at the top of the accepted day range.
	if got := fixBy(0, int(maxDay)); got != int(int64(maxDay)+180) {
		t.Fatalf("fixBy at maxDay = %d", got)
	}
	if got := fixBy(95, int(maxDay)); got != int(int64(maxDay)+7) {
		t.Fatalf("fixBy(95, maxDay) = %d", got)
	}

	// maximum single-exposure weight at full volume still fits int64
	st := newTestState()
	st.deployments["d1"].Criticality = 5
	ed := 0
	adv := &Advisory{Severity: 100, ExploitedDay: &ed}
	ex := &Exposure{FixBy: 0}
	if w := st.exposureWeight(ex, st.deployments["d1"], adv, 10); w != 25000 {
		t.Fatalf("max weight = %d want 25000", w)
	}
	const maxOpenExposures = 300 * 600
	if int64(maxOpenExposures)*25000 >= int64(^uint64(0)>>1) {
		t.Fatal("max risk could overflow int64")
	}
}

func TestReplayBadLastLineAndMiddleFatal(t *testing.T) {
	dir := t.TempDir()
	ts := startServer(t, dir)
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":1}`, 201)
	before := ts.expect("GET", "/summary", "ops", "", "", 200)
	ts.stop()

	logPath := filepath.Join(dir, logFileName)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(strings.Repeat("\x00", 16) + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	ts2 := startServer(t, dir)
	after := ts2.expect("GET", "/summary", "ops", "", "", 200)
	if !bytes.Equal(before, after) {
		t.Fatalf("state changed after bad last line: %s vs %s", before, after)
	}
	ts2.expect("POST", "/releases", "feed", "r2", `{"package":"libz","version":"2.0.0","day":2}`, 201)
	ts2.stop()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.SplitAfter(string(data), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) < 2 {
		t.Fatalf("expected multiple log lines, got %d", len(lines))
	}
	newLog := lines[0] + "not-json-in-the-middle\n" + strings.Join(lines[1:], "")
	if err := os.WriteFile(logPath, []byte(newLog), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := NewState(dir); err == nil {
		st.Close()
		t.Fatal("expected replay to reject a bad middle line")
	}
}

func TestPersistFailureCallsFatal(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	origFatal := fatalPersist
	origSync := syncLogFile
	defer func() {
		fatalPersist = origFatal
		syncLogFile = origSync
	}()

	type persistPanic struct{ err error }
	fatalCalled := false
	fatalPersist = func(err error) {
		fatalCalled = true
		panic(persistPanic{err})
	}
	syncLogFile = func(f *os.File) error { return errors.New("disk full") }

	req := httptest.NewRequest("POST", "/releases",
		strings.NewReader(`{"package":"libz","version":"1.0.0","day":1}`))
	req.Header.Set("Authorization", "Bearer feed")
	req.Header.Set("Idempotency-Key", "fail1")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	func() {
		defer func() { _ = recover() }()
		newMux(ts.st).ServeHTTP(rec, req)
	}()
	if !fatalCalled {
		t.Fatal("persist failure did not call fatalPersist")
	}
}

func TestGroupCommitWaitsForDurableBeforeResponse(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	origSync := syncLogFile
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer func() {
		unblock()
		syncLogFile = origSync
	}()
	syncLogFile = func(f *os.File) error {
		startOnce.Do(func() { close(started) })
		<-release
		return f.Sync()
	}

	do := func(method, path, token, key, body string) (int, error) {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, ts.srv.URL+path, rdr)
		if err != nil {
			return 0, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, nil
	}

	writeRes := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			st, err := do("POST", "/releases", "feed", fmt.Sprintf("gc%d", i),
				fmt.Sprintf(`{"package":"p%d","version":"1.0.0","day":1}`, i))
			if err == nil && st != 201 {
				err = fmt.Errorf("status %d", st)
			}
			writeRes <- err
		}(i)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("committer did not start")
	}
	// No response may arrive while sync is blocked.
	select {
	case err := <-writeRes:
		t.Fatalf("write returned before fsync: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	getDone := make(chan error, 1)
	go func() {
		st, err := do("GET", "/summary", "ops", "", "")
		if err == nil && st != 200 {
			err = fmt.Errorf("summary status %d", st)
		}
		getDone <- err
	}()
	select {
	case err := <-getDone:
		t.Fatalf("GET observed unpersisted state: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	unblock()
	for i := 0; i < 2; i++ {
		if err := <-writeRes; err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-getDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("GET did not complete after commit")
	}
}

func TestSyncDirOnFirstLogCreate(t *testing.T) {
	orig := syncDirHook
	defer func() { syncDirHook = orig }()
	calls := 0
	syncDirHook = func(dir string) {
		calls++
		syncDirectory(dir)
	}
	dir := t.TempDir()
	st, err := NewState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if calls < 1 {
		t.Fatalf("syncDir not called on first create: calls=%d", calls)
	}
	if _, err := os.Stat(filepath.Join(dir, logFileName)); err != nil {
		t.Fatalf("log file missing: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	calls = 0
	st2, err := NewState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st2.Close(); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("syncDir called on reopen: calls=%d", calls)
	}
}

func TestJSONCatchAllErrors(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	cases := []struct{ method, path string }{
		{"GET", "/nope"},
		{"POST", "/nope"},
		{"GET", "/releases"},
		{"PUT", "/summary"},
		{"DELETE", "/health"},
	}
	for _, c := range cases {
		st, body := ts.req(c.method, c.path, "ops", "", "")
		if st != 404 {
			t.Fatalf("%s %s: status %d body %s", c.method, c.path, st, body)
		}
		m := decodeMap(t, body)
		em, ok := m["error"].(map[string]interface{})
		if !ok || em["code"] != "not_found" || em["message"] == "" {
			t.Fatalf("%s %s: bad JSON error %s", c.method, c.path, body)
		}
	}
}

func TestQueryIntegerSyntax(t *testing.T) {
	good := map[string]int64{
		"0": 0, "1": 1, "100": 100, "500": 500,
		"9007199254740992":    9007199254740992,
		"9007199254740993":    9007199254740993,
		"9223372036854775807": 9223372036854775807,
	}
	for s, want := range good {
		got, ok := parseStrictInt(s)
		if !ok || got != want {
			t.Errorf("parseStrictInt(%q)=(%d,%v) want (%d,true)", s, got, ok, want)
		}
	}
	for _, s := range []string{"", "01", "00", "007", "+1", "-1", "1.0", "1 ", " 1", "1e2", "abc", "9223372036854775808"} {
		if v, ok := parseStrictInt(s); ok {
			t.Errorf("parseStrictInt(%q)=%d true, want false", s, v)
		}
	}
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)
	for _, q := range []string{"limit=01", "limit=001", "limit=+1", "limit=1.0", "limit=1e2", "limit=%201", "limit=9007199254740993", "limit=9223372036854775808"} {
		ts.expect("GET", "/exposures?"+q, "ops", "", "", 422)
	}
	ts.expect("GET", "/exposures?limit=1", "ops", "", "", 200)
	ts.expect("GET", "/exposures?limit=500", "ops", "", "", 200)
}

func TestResetUniquenessNamespaces(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()

	// Within each namespace duplicates are invalid.
	dups := []string{
		`{"teams":[{"team_id":"t1","token":"a"},{"team_id":"t1","token":"b"}],"deployments":[],"feed_token":"f","scanner_token":"s","ops_token":"o"}`,
		`{"teams":[{"team_id":"t1","token":"a"}],"deployments":[{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[0]},{"deployment_id":"d1","team_id":"t1","criticality":3,"windows":[1]}],"feed_token":"f","scanner_token":"s","ops_token":"o"}`,
		`{"teams":[{"team_id":"t1","token":"dup"},{"team_id":"t2","token":"dup"}],"deployments":[],"feed_token":"f","scanner_token":"s","ops_token":"o"}`,
		`{"teams":[{"team_id":"t1","token":"f"}],"deployments":[],"feed_token":"f","scanner_token":"s","ops_token":"o"}`,
		`{"teams":[{"team_id":"t1","token":"a"}],"deployments":[],"feed_token":"f","scanner_token":"f","ops_token":"o"}`,
		`{"teams":[{"team_id":"t1","token":"a"}],"deployments":[],"feed_token":"f","scanner_token":"s","ops_token":"s"}`,
	}
	for i, body := range dups {
		st, resp := ts.req("POST", "/_test/reset", "", "", body)
		if st != 422 || errorCode(t, resp) != "validation_failed" {
			t.Fatalf("duplicate case %d: status %d body %s", i, st, resp)
		}
	}

	// Ids and tokens occupy separate namespaces: a team id may equal a
	// deployment id and a token may equal an id.
	cross := `{
      "teams":[{"team_id":"same","token":"same"}],
      "deployments":[{"deployment_id":"same","team_id":"same","criticality":3,"windows":[0]}],
      "feed_token":"feed-token","scanner_token":"scanner-token","ops_token":"ops-token"}`
	ts.expect("POST", "/_test/reset", "", "", cross, 204)
	dep := decodeMap(t, ts.expect("GET", "/deployments/same", "same", "", "", 200))["deployment"].(map[string]interface{})
	if dep["deployment_id"] != "same" || dep["team_id"] != "same" {
		t.Fatalf("cross-namespace reset lost state: %v", dep)
	}
}

func TestQueryCombinedValidationOrder(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)

	// Request validation (limit/after syntax) runs before state checks on
	// deployment_id, matching §4's order (validation before "state the request
	// needs"), regardless of whether deployment_id is unknown or another team's.
	for _, q := range []string{
		"deployment_id=nope&limit=0",
		"deployment_id=nope&limit=abc",
		"deployment_id=nope&after=bad",
		"deployment_id=d2&limit=0",
		"deployment_id=d2&after=a/b/c",
		"after=bad&limit=501",
	} {
		ts.expect("GET", "/exposures?"+q, "ops", "", "", 422)
	}
	ts.expect("GET", "/exposures?deployment_id=nope&limit=0", "team1", "", "", 422)
	ts.expect("GET", "/exposures?deployment_id=d2&limit=0", "team1", "", "", 422)
	// With syntactically valid parameters, state checks decide.
	ts.expect("GET", "/exposures?deployment_id=d2&limit=1", "team1", "", "", 404)
	ts.expect("GET", "/exposures?deployment_id=nope&limit=1", "ops", "", "", 404)
	ts.expect("GET", "/exposures?deployment_id=d1&limit=1", "team1", "", "", 200)
}

func TestImportNullArrayElementsRejected(t *testing.T) {
	ts := startServer(t, t.TempDir())
	defer ts.stop()
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":0}`, 201)
	ts.expect("POST", "/releases", "feed", "r2", `{"package":"libz","version":"2.0.0","day":0}`, 201)
	ts.expect("POST", "/advisories", "feed", "a1",
		`{"advisory_id":"A1","package":"libz","ranges":[{"introduced":"1.0.0","fixed":"2.0.0"}],"severity":50,"likelihood":10,"day":1}`, 201)
	ts.expect("POST", "/deployments/d1/scans", "scanner", "s1", `{"day":2,"packages":[{"package":"libz","version":"1.0.0"}]}`, 200)
	ts.expect("POST", "/plans", "ops", "p1", `{"day":3,"slots":1}`, 201)
	doc := ts.expect("GET", "/_test/export", "", "", "", 200)

	ts2 := startServer(t, t.TempDir())
	defer ts2.stop()
	ts2.reset(fixtureReset)
	base := ts2.expect("GET", "/summary", "ops", "", "", 200)

	var outer map[string]json.RawMessage
	if err := json.Unmarshal(doc, &outer); err != nil {
		t.Fatal(err)
	}
	var content map[string]json.RawMessage
	if err := json.Unmarshal(outer["content"], &content); err != nil {
		t.Fatal(err)
	}
	fields := []string{"teams", "deployments", "releases", "advisories", "exposures", "plans", "idempotency"}
	for _, field := range fields {
		var arr []json.RawMessage
		if err := json.Unmarshal(content[field], &arr); err != nil {
			t.Fatal(err)
		}
		if len(arr) == 0 {
			t.Fatalf("export has empty %s array", field)
		}
		arr[0] = json.RawMessage(`null`)
		badArr, err := json.Marshal(arr)
		if err != nil {
			t.Fatal(err)
		}
		badContent := make(map[string]json.RawMessage, len(content))
		for k, v := range content {
			badContent[k] = v
		}
		badContent[field] = badArr
		badBytes, err := json.Marshal(badContent)
		if err != nil {
			t.Fatal(err)
		}
		sum, err := contentChecksum(badBytes)
		if err != nil {
			t.Fatal(err)
		}
		badDoc, err := json.Marshal(map[string]json.RawMessage{
			"format":   outer["format"],
			"checksum": json.RawMessage(`"` + sum + `"`),
			"content":  badBytes,
		})
		if err != nil {
			t.Fatal(err)
		}
		st, resp := ts2.req("POST", "/_test/import", "", "", string(badDoc))
		if st != 422 || errorCode(t, resp) != "validation_failed" {
			t.Fatalf("null %s[0]: status %d body %s", field, st, resp)
		}
	}
	after := ts2.expect("GET", "/summary", "ops", "", "", 200)
	if !bytes.Equal(base, after) {
		t.Fatalf("rejected import changed state: %s vs %s", base, after)
	}

	// Direct validator must also reject nil pointer elements without panicking.
	if err := validateSnapshot(&snapshotContent{}); err == nil {
		t.Fatal("empty snapshot accepted")
	}
	// Minimal snapshot with nil pointer array elements, constructed in Go.
	validBase := func() *snapshotContent {
		return &snapshotContent{
			Teams:        []teamSnapshot{{TeamID: "t1", Token: "tok1"}},
			FeedToken:    "f",
			ScannerToken: "s",
			OpsToken:     "o",
			TokensHeld:   []string{"f", "s", "o", "tok1"},
			Deployments:  []*Deployment{},
			Releases:     []releaseSnapshot{},
			Advisories:   []*Advisory{},
			Exposures:    []*Exposure{},
			Plans:        []*Plan{},
			Idempotency:  []*idempotencyRecord{},
			HighestDay:   0,
		}
	}
	checks := []func(*snapshotContent){
		func(s *snapshotContent) { s.Deployments = []*Deployment{nil} },
		func(s *snapshotContent) { s.Advisories = []*Advisory{nil} },
		func(s *snapshotContent) { s.Exposures = []*Exposure{nil} },
		func(s *snapshotContent) { s.Plans = []*Plan{nil} },
		func(s *snapshotContent) { s.Idempotency = []*idempotencyRecord{nil} },
	}
	for i, mutate := range checks {
		s := validBase()
		mutate(s)
		if err := validateSnapshot(s); err == nil {
			t.Fatalf("nil element case %d accepted", i)
		}
	}
	if err := validateSnapshot(validBase()); err != nil {
		t.Fatalf("valid base snapshot rejected: %v", err)
	}
}

func TestReplayTornFinalLineAtEveryOffset(t *testing.T) {
	dir := t.TempDir()
	ts := startServer(t, dir)
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":1}`, 201)
	ts.expect("POST", "/releases", "feed", "r2", `{"package":"libz","version":"2.0.0","day":2}`, 201)
	ts.stop()

	logPath := filepath.Join(dir, logFileName)
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	// Drop the trailing empty element after the final newline.
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 3 {
		t.Fatalf("expected reset + two release lines, got %d", len(lines))
	}
	prefix := strings.Join(lines[:len(lines)-1], "")
	lastLine := strings.TrimSuffix(lines[len(lines)-1], "\n")
	for cut := 0; cut <= len(lastLine); cut++ {
		cutDir := filepath.Join(t.TempDir(), "cut")
		if err := os.MkdirAll(cutDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cutDir, logFileName), []byte(prefix+lastLine[:cut]), 0o644); err != nil {
			t.Fatal(err)
		}
		st, err := NewState(cutDir)
		if err != nil {
			t.Fatalf("cut %d/%d: NewState: %v", cut, len(lastLine), err)
		}
		if st.highestDay != 1 {
			t.Fatalf("cut %d: highestDay=%d want 1", cut, st.highestDay)
		}
		if _, ok := st.releases["libz"]["2.0.0"]; ok {
			t.Fatalf("cut %d: torn final record was applied", cut)
		}
		if _, ok := st.releases["libz"]["1.0.0"]; !ok {
			t.Fatalf("cut %d: committed record lost", cut)
		}
		if _, ok := st.idempotency["feed\x00r1"]; !ok {
			t.Fatalf("cut %d: committed idempotency record lost", cut)
		}
		if fi, err := os.Stat(filepath.Join(cutDir, logFileName)); err != nil {
			t.Fatalf("cut %d: Stat: %v", cut, err)
		} else if fi.Size() != int64(len(prefix)) {
			t.Fatalf("cut %d: tampered tail not truncated: size %d want %d", cut, fi.Size(), len(prefix))
		}
		if err := st.Close(); err != nil {
			t.Fatalf("cut %d: Close: %v", cut, err)
		}
	}
}

func TestReplayPartiallyAppliedBatchLastLineRolledBack(t *testing.T) {
	dir := t.TempDir()
	ts := startServer(t, dir)
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":1}`, 201)
	before := ts.expect("GET", "/summary", "ops", "", "", 200)
	ts.stop()

	logPath := filepath.Join(dir, logFileName)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	// First sub-record mutates state; second panics on an unknown deployment.
	corrupt := `{"type":"batch","data":[` +
		`{"type":"release","data":{"package":"libz","version":"2.0.0","day":2}},` +
		`{"type":"scan","data":{"deployment_id":"nope","day":2,"packages":[]}}]}` + "\n"
	if _, err := f.WriteString(corrupt); err != nil {
		t.Fatal(err)
	}
	f.Close()

	ts2 := startServer(t, dir)
	defer ts2.stop()
	after := ts2.expect("GET", "/summary", "ops", "", "", 200)
	if !bytes.Equal(before, after) {
		t.Fatalf("partial batch mutation survived truncation: %s vs %s", before, after)
	}
	if _, ok := ts2.st.releases["libz"]["2.0.0"]; ok {
		t.Fatal("discarded batch sub-record present after replay")
	}
	if ts2.st.highestDay != 1 {
		t.Fatalf("highestDay=%d want 1", ts2.st.highestDay)
	}
}

func TestReplaySemanticallyInvalidLastLineTruncated(t *testing.T) {
	dir := t.TempDir()
	ts := startServer(t, dir)
	ts.reset(fixtureReset)
	ts.expect("POST", "/releases", "feed", "r1", `{"package":"libz","version":"1.0.0","day":1}`, 201)
	before := ts.expect("GET", "/summary", "ops", "", "", 200)
	ts.stop()

	logPath := filepath.Join(dir, logFileName)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	// Complete JSON that would panic a naive apply (unknown deployment scan).
	if _, err := f.WriteString(`{"type":"scan","data":{"deployment_id":"nope","day":0,"packages":[]}}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	ts2 := startServer(t, dir)
	defer ts2.stop()
	after := ts2.expect("GET", "/summary", "ops", "", "", 200)
	if !bytes.Equal(before, after) {
		t.Fatalf("state changed after invalid last line: %s vs %s", before, after)
	}
	// Truncation left a clean tail: a new write and restart still work.
	ts2.expect("POST", "/releases", "feed", "r2", `{"package":"libz","version":"2.0.0","day":2}`, 201)
}

func TestPlannerClosesAllAdvisoriesForPair(t *testing.T) {
	st := newTestState()
	st.applyRelease("libz", "1.0.0", 0)
	st.applyRelease("libz", "1.5.0", 0)
	st.applyRelease("libz", "2.0.0", 0)
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A1", Package: "libz",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 75, PublishedDay: 0,
	})
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A2", Package: "libz",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("1.5.0")}},
		Severity: 90, PublishedDay: 0,
	})
	st.applyScan("d1", 0, []PackageVersion{{"libz", "1.0.0"}})

	// 1.5.0 closes only A2; 2.0.0 closes both A1 and A2.
	got := st.computePlan(7, 1)
	want := []Upgrade{{"d1", "libz", "2.0.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("computePlan = %v want %v", got, want)
	}
}

func TestPlannerRanksByTotalWeightClosed(t *testing.T) {
	st := newTestState()
	st.deployments["d1"].Criticality = 1
	st.deployments["d2"].Criticality = 1
	for _, pkg := range []string{"liba", "libb"} {
		st.applyRelease(pkg, "1.0.0", 0)
		st.applyRelease(pkg, "2.0.0", 0)
	}
	// d1/liba closes two 50-weight advisories = 100 total.
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A1", Package: "liba",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 50, PublishedDay: 0,
	})
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A2", Package: "liba",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 50, PublishedDay: 0,
	})
	// d2/libb closes one 75-weight advisory.
	st.applyAdvisory(&Advisory{
		AdvisoryID: "B1", Package: "libb",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 75, PublishedDay: 0,
	})
	st.applyScan("d1", 0, []PackageVersion{{"liba", "1.0.0"}})
	st.applyScan("d2", 0, []PackageVersion{{"libb", "1.0.0"}})

	got := st.computePlan(7, 1)
	want := []Upgrade{{"d1", "liba", "2.0.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("computePlan = %v want %v", got, want)
	}
}

func TestPlannerPrioritizesFutureRisk(t *testing.T) {
	// Higher exploitation likelihood ranks ahead when current weights tie.
	st := newTestState()
	st.deployments["d1"].Criticality = 1
	st.deployments["d2"].Criticality = 1
	for _, pkg := range []string{"liba", "libb"} {
		st.applyRelease(pkg, "1.0.0", 0)
		st.applyRelease(pkg, "2.0.0", 0)
	}
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A1", Package: "liba",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 50, Likelihood: 900, PublishedDay: 0,
	})
	st.applyAdvisory(&Advisory{
		AdvisoryID: "B1", Package: "libb",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 50, Likelihood: 0, PublishedDay: 0,
	})
	st.applyScan("d1", 0, []PackageVersion{{"liba", "1.0.0"}})
	st.applyScan("d2", 0, []PackageVersion{{"libb", "1.0.0"}})
	got := st.computePlan(7, 1)
	want := []Upgrade{{"d1", "liba", "2.0.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("likelihood ranking: computePlan = %v want %v", got, want)
	}

	// An exposure close to fix_by ranks ahead of an otherwise equal one
	// whose fix_by is far away.
	st = newTestState()
	st.deployments["d1"].Criticality = 1
	st.deployments["d2"].Criticality = 1
	for _, pkg := range []string{"liba", "libb"} {
		st.applyRelease(pkg, "1.0.0", 0)
		st.applyRelease(pkg, "2.0.0", 0)
	}
	st.applyAdvisory(&Advisory{
		AdvisoryID: "A1", Package: "liba",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 50, PublishedDay: 0,
	})
	st.applyAdvisory(&Advisory{
		AdvisoryID: "B1", Package: "libb",
		Ranges:   []Range{{strPtr("1.0.0"), strPtr("2.0.0")}},
		Severity: 50, PublishedDay: 40,
	})
	st.applyScan("d1", 0, []PackageVersion{{"liba", "1.0.0"}})
	st.applyScan("d2", 40, []PackageVersion{{"libb", "1.0.0"}})
	// day 84: A1 fix_by 90 (6 days left, inside ramp); B1 fix_by 130 (46 left).
	got = st.computePlan(84, 1)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fix_by ranking: computePlan = %v want %v", got, want)
	}
}

func TestPlannerRules3And4Randomized(t *testing.T) {
	rng := rand.New(rand.NewSource(20261221))
	allVersions := []string{"1.0.0", "1.1.0", "1.2.0", "2.0.0", "2.5.0", "3.0.0"}
	for iter := 0; iter < 120; iter++ {
		st := newTestState()
		day := rng.Intn(28)
		slots := rng.Intn(6)
		for _, id := range []string{"d1", "d2"} {
			dep := st.deployments[id]
			dep.Criticality = 1 + rng.Intn(5)
			dep.Windows = []int{day % 7}
			if rng.Intn(3) == 0 {
				dep.Windows = append(dep.Windows, (day+1)%7)
			}
		}
		pkgs := []string{"liba", "libb", "libc"}
		for _, pkg := range pkgs {
			for _, v := range allVersions {
				if rng.Intn(2) == 0 {
					st.applyRelease(pkg, v, 0)
				}
			}
		}
		advCount := 1 + rng.Intn(6)
		for i := 0; i < advCount; i++ {
			pkg := pkgs[rng.Intn(len(pkgs))]
			intro := allVersions[rng.Intn(len(allVersions))]
			fixed := allVersions[rng.Intn(len(allVersions))]
			if compareVersions(intro, fixed) >= 0 {
				fixed = ""
			}
			var ranges []Range
			if fixed == "" {
				ranges = []Range{{strPtr(intro), nil}}
			} else {
				ranges = []Range{{strPtr(intro), strPtr(fixed)}}
			}
			if i == advCount-1 && fixed != "" && rng.Intn(2) == 0 {
				ranges = []Range{{nil, strPtr(fixed)}}
			}
			st.applyAdvisory(&Advisory{
				AdvisoryID: fmt.Sprintf("A%d", i), Package: pkg,
				Ranges: ranges, Severity: rng.Intn(101),
				Likelihood: rng.Intn(1001), PublishedDay: 0,
				ExploitedDay: func() *int {
					if rng.Intn(4) == 0 {
						d := rng.Intn(day + 1)
						return &d
					}
					return nil
				}(),
			})
		}
		for _, id := range []string{"d1", "d2"} {
			var running []PackageVersion
			for _, pkg := range pkgs {
				if rng.Intn(2) == 0 {
					continue
				}
				// pick a released version of pkg, if any
				var released []string
				for _, v := range allVersions {
					if _, ok := st.releases[pkg][v]; ok {
						released = append(released, v)
					}
				}
				if len(released) == 0 {
					continue
				}
				running = append(running, PackageVersion{pkg, released[rng.Intn(len(released))]})
			}
			st.applyScan(id, 0, running)
		}
		plan := st.computePlan(day, slots)
		plan2 := st.computePlan(day, slots)
		if !reflect.DeepEqual(plan, plan2) {
			t.Fatalf("iter %d: nondeterministic plan %v vs %v", iter, plan, plan2)
		}
		validatePlanRules(t, st, day, slots, plan)
	}
}

// validatePlanRules checks §1 rules 3 and 4 for a plan against st.
func validatePlanRules(t *testing.T, st *State, day, slots int, plan []Upgrade) {
	t.Helper()
	if len(plan) > slots {
		t.Fatalf("plan has %d upgrades > %d slots", len(plan), slots)
	}
	done := map[string]bool{}
	runningByDep := map[string]map[string]version{}
	for id, dep := range st.deployments {
		pm := map[string]version{}
		for _, p := range dep.Packages {
			pm[p.Package] = parseVersion(p.Version)
		}
		runningByDep[id] = pm
	}
	for _, u := range plan {
		dep := st.deployments[u.DeploymentID]
		if dep == nil {
			t.Fatalf("unknown deployment %q", u.DeploymentID)
		}
		if !windowIncludes(dep.Windows, day) {
			t.Fatalf("%s outside windows on day %d", u.DeploymentID, day)
		}
		run, ok := runningByDep[u.DeploymentID][u.Package]
		if !ok {
			t.Fatalf("%s does not run %s", u.DeploymentID, u.Package)
		}
		if _, ok := st.releases[u.Package][u.Version]; !ok {
			t.Fatalf("%s %s not released", u.Package, u.Version)
		}
		if compareParsed(parseVersion(u.Version), run) <= 0 {
			t.Fatalf("%s %s not newer than running version", u.Package, u.Version)
		}
		key := u.DeploymentID + "\x00" + u.Package
		if done[key] {
			t.Fatalf("%s %s upgraded twice", u.DeploymentID, u.Package)
		}
		done[key] = true
	}
	if len(plan) >= slots {
		return
	}
	// Rule 4: no unselected (dep, pkg) with a windowed open exposure has any
	// released version that would close one of its open exposures.
	for _, e := range st.sortedExposureEntries() {
		ex, dep, adv := e.ex, e.dep, e.adv
		if dep == nil || adv == nil || !windowIncludes(dep.Windows, day) {
			continue
		}
		if done[ex.DeploymentID+"\x00"+ex.Package] {
			continue
		}
		run, ok := runningByDep[ex.DeploymentID][ex.Package]
		if !ok {
			continue
		}
		for ver := range st.releases[ex.Package] {
			if compareParsed(parseVersion(ver), run) > 0 && !adv.containsVersion(ver) {
				t.Fatalf("rule 4: under-full plan with closable %s/%s (exposure %s)",
					ex.DeploymentID, ex.Package, ex.AdvisoryID)
			}
		}
	}
}

func TestMaxVolumePerformance(t *testing.T) {
	if testing.Short() {
		t.Skip("max-volume performance test skipped in -short mode")
	}
	dir := t.TempDir()
	ts := startServer(t, dir)
	defer ts.stop()

	timedOn := func(srv *testServer, limit time.Duration, method, path, token, key, body string, want int) []byte {
		t.Helper()
		start := time.Now()
		status, resp := srv.req(method, path, token, key, body)
		elapsed := time.Since(start)
		if status != want {
			t.Fatalf("%s %s: status %d want %d body=%s", method, path, status, want, resp)
		}
		if elapsed >= limit {
			t.Fatalf("%s %s took %v (limit %v)", method, path, elapsed, limit)
		}
		return resp
	}
	timed := func(limit time.Duration, method, path, token, key, body string, want int) []byte {
		t.Helper()
		return timedOn(ts, limit, method, path, token, key, body, want)
	}

	const (
		teamsN       = 20
		depsN        = 300
		packagesN    = 100
		releasesEach = 30
		advisoriesPk = 6
		packagesDep  = 30
	)
	teams := make([]map[string]interface{}, teamsN)
	for i := range teams {
		teams[i] = map[string]interface{}{
			"team_id": fmt.Sprintf("t%02d", i), "token": fmt.Sprintf("team-token-%02d", i),
		}
	}
	deployments := make([]map[string]interface{}, depsN)
	for i := range deployments {
		deployments[i] = map[string]interface{}{
			"deployment_id": fmt.Sprintf("d%03d", i),
			"team_id":       fmt.Sprintf("t%02d", i%teamsN),
			"criticality":   1 + (i % 5),
			"windows":       []int{0, 4},
		}
	}
	resetBody := map[string]interface{}{
		"teams": teams, "deployments": deployments,
		"feed_token": "feed", "scanner_token": "scanner", "ops_token": "ops",
	}
	rb, _ := json.Marshal(resetBody)
	timed(10*time.Second, "POST", "/_test/reset", "", "", string(rb), 204)

	keySeq := 0
	nextKey := func() string {
		keySeq++
		return fmt.Sprintf("vol-%d", keySeq)
	}
	packages := make([]string, packagesN)
	versions := make([]string, releasesEach)
	for i := range packages {
		packages[i] = fmt.Sprintf("pkg%03d", i)
	}
	for v := range versions {
		versions[v] = fmt.Sprintf("1.%d.0", v)
	}
	for _, pkg := range packages {
		for _, ver := range versions {
			body := fmt.Sprintf(`{"package":%q,"version":%q,"day":0}`, pkg, ver)
			timed(time.Second, "POST", "/releases", "feed", nextKey(), body, 201)
		}
	}
	severities := make(map[string][]int, packagesN)
	advNum := 0
	for pi, pkg := range packages {
		for j := 0; j < advisoriesPk; j++ {
			advNum++
			sev := (pi*7 + j*13) % 101
			lik := (pi*17 + j*29) % 1001
			severities[pkg] = append(severities[pkg], sev)
			body := fmt.Sprintf(`{"advisory_id":"ADV-%04d","package":%q,"ranges":[{"introduced":"1.0.0","fixed":"1.2.0"}],"severity":%d,"likelihood":%d,"day":0}`,
				advNum, pkg, sev, lik)
			timed(time.Second, "POST", "/advisories", "feed", nextKey(), body, 201)
		}
	}
	var expectedRisk int64
	runs := make(map[string][]string, depsN)
	for i, dep := range deployments {
		did := dep["deployment_id"].(string)
		running := make([]string, packagesDep)
		for j := range running {
			running[j] = packages[(i+j)%packagesN]
		}
		runs[did] = running
		pkgs := make([]map[string]string, packagesDep)
		for j, pkg := range running {
			pkgs[j] = map[string]string{"package": pkg, "version": "1.0.0"}
		}
		body, _ := json.Marshal(map[string]interface{}{"day": 0, "packages": pkgs})
		timed(time.Second, "POST", "/deployments/"+did+"/scans", "scanner", nextKey(), string(body), 200)
		var sumSev int64
		for _, pkg := range running {
			for _, s := range severities[pkg] {
				sumSev += int64(s)
			}
		}
		expectedRisk += int64(dep["criticality"].(int)) * sumSev
	}

	sumBody := timed(time.Second, "GET", "/summary", "ops", "", "", 200)
	sum := decodeMap(t, sumBody)
	if sum["day"].(float64) != 0 || sum["open_exposures"].(float64) != 54000 ||
		sum["overdue"].(float64) != 0 || sum["exploited_open"].(float64) != 0 ||
		int64(sum["risk"].(float64)) != expectedRisk {
		t.Fatalf("unexpected day0 summary: %s (want risk %d)", sumBody, expectedRisk)
	}

	// Page through all 54,000 exposures at limit=500; every page under 1s.
	after := ""
	previous := ""
	totalPages, totalRows := 0, 0
	var firstPage []byte
	for {
		path := "/exposures?limit=500"
		if after != "" {
			path += "&after=" + after
		}
		body := timed(time.Second, "GET", path, "ops", "", "", 200)
		if firstPage == nil {
			firstPage = append([]byte(nil), body...)
		}
		page := decodeMap(t, body)
		rows := page["exposures"].([]interface{})
		totalPages++
		totalRows += len(rows)
		for _, row := range rows {
			e := row.(map[string]interface{})
			pair := e["deployment_id"].(string) + "/" + e["advisory_id"].(string)
			if previous != "" && pair <= previous {
				t.Fatalf("exposures out of order: %s after %s", pair, previous)
			}
			previous = pair
		}
		if !page["has_more"].(bool) {
			break
		}
		if len(rows) == 0 {
			t.Fatal("has_more true with empty page")
		}
		last := rows[len(rows)-1].(map[string]interface{})
		after = last["deployment_id"].(string) + "/" + last["advisory_id"].(string)
	}
	if totalRows != 54000 || totalPages < 2 {
		t.Fatalf("paged %d rows in %d pages", totalRows, totalPages)
	}

	// Plan at day 0 with 1000 slots.
	planBody := `{"day":0,"slots":1000}`
	plan0 := timed(time.Second, "POST", "/plans", "ops", "vol-plan-0", planBody, 201)
	pm := decodeMap(t, plan0)["plan"].(map[string]interface{})
	upgrades := pm["upgrades"].([]interface{})
	if len(upgrades) != 1000 {
		t.Fatalf("day0 plan has %d upgrades want 1000", len(upgrades))
	}
	seenPairs := map[string]bool{}
	for _, raw := range upgrades {
		u := raw.(map[string]interface{})
		did, pkg, ver := u["deployment_id"].(string), u["package"].(string), u["version"].(string)
		if _, ok := runs[did]; !ok {
			t.Fatalf("plan names unknown deployment %q", did)
		}
		if ver != "1.2.0" {
			t.Fatalf("plan target %q want 1.2.0", ver)
		}
		pair := did + "\x00" + pkg
		if seenPairs[pair] {
			t.Fatalf("duplicate pair in plan: %s/%s", did, pkg)
		}
		seenPairs[pair] = true
	}
	replay0 := timed(time.Second, "POST", "/plans", "ops", "vol-plan-0", planBody, 201)
	if !bytes.Equal(plan0, replay0) {
		t.Fatal("plan idempotent replay changed body")
	}

	// Advance to day 179 (the last day of the 180-day volume window) and
	// exercise the overdue summary and a second plan day.
	timed(time.Second, "POST", "/deployments/d000/changes", "ops", nextKey(),
		`{"day":179,"criticality":4}`, 200)
	sum179Body := timed(time.Second, "GET", "/summary", "ops", "", "", 200)
	sum179 := decodeMap(t, sum179Body)
	if sum179["day"].(float64) != 179 || sum179["open_exposures"].(float64) != 54000 ||
		sum179["overdue"].(float64) == 0 || sum179["risk"].(float64) <= sum["risk"].(float64) {
		t.Fatalf("unexpected day179 summary: %s", sum179Body)
	}
	plan175 := timed(time.Second, "POST", "/plans", "ops", nextKey(), `{"day":179,"slots":1000}`, 201)
	pm175 := decodeMap(t, plan175)["plan"].(map[string]interface{})
	if len(pm175["upgrades"].([]interface{})) != 1000 {
		t.Fatalf("day179 plan did not fill 1000 slots")
	}

	page179 := timed(time.Second, "GET", "/exposures?limit=500", "ops", "", "", 200)

	// Export/import round trip.
	exportBody := timed(time.Second, "GET", "/_test/export", "", "", "", 200)
	ts2 := startServer(t, t.TempDir())
	defer ts2.stop()
	startImport := time.Now()
	stImp, impResp := ts2.req("POST", "/_test/import", "", "", string(exportBody))
	if stImp != 204 {
		t.Fatalf("import status %d body=%s", stImp, impResp)
	}
	if elapsed := time.Since(startImport); elapsed >= time.Second {
		t.Fatalf("import took %v (limit 1s)", elapsed)
	}
	if got := timedOn(ts2, time.Second, "GET", "/summary", "ops", "", "", 200); !bytes.Equal(got, sum179Body) {
		t.Fatalf("imported summary differs: %s vs %s", got, sum179Body)
	}
	if got := timedOn(ts2, time.Second, "GET", "/exposures?limit=500", "ops", "", "", 200); !bytes.Equal(got, page179) {
		t.Fatal("imported exposures first page differs")
	}
	replayAfterImport := timedOn(ts2, time.Second, "POST", "/plans", "ops", "vol-plan-0", planBody, 201)
	if !bytes.Equal(plan0, replayAfterImport) {
		t.Fatal("plan replay after import changed")
	}

	// Restart from the same data directory; state and idempotent replay survive.
	ts.stop()
	startRestart := time.Now()
	ts3 := startServer(t, dir)
	defer ts3.stop()
	restartElapsed := time.Since(startRestart)
	if restartElapsed >= 60*time.Second {
		t.Fatalf("restart replay took %v", restartElapsed)
	}
	t.Logf("max-volume restart replay time: %v", restartElapsed)
	sumRestart := timedOn(ts3, time.Second, "GET", "/summary", "ops", "", "", 200)
	if !bytes.Equal(sumRestart, sum179Body) {
		t.Fatalf("summary after restart differs: %s vs %s", sumRestart, sum179Body)
	}
	if got := timedOn(ts3, time.Second, "GET", "/exposures?limit=500", "ops", "", "", 200); !bytes.Equal(got, page179) {
		t.Fatal("exposures first page after restart differs")
	}
	replayAfterRestart := timedOn(ts3, time.Second, "POST", "/plans", "ops", "vol-plan-0", planBody, 201)
	if !bytes.Equal(plan0, replayAfterRestart) {
		t.Fatal("plan replay after restart changed")
	}
}

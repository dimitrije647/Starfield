package main

import (
	"reflect"
	"testing"
)

func strPtr(s string) *string { return &s }

func TestVersionValidation(t *testing.T) {
	valid := []string{"0.0.0", "1.0.0", "1.10.0", "0.1.2", "999999999.999999999.999999999", "1.0.0"}
	invalid := []string{"", "1", "1.0", "1.0.0.0", "01.0.0", "1.01.0", "1.0.00", "1.0.0-alpha",
		"1000000000.0.0", "1.0.-1", "a.b.c", "1.0.0 ", " 1.0.0", "1..0", "1.0.0\n"}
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
		releases:    map[string]map[string]int{},
		advisories:  map[string]*Advisory{},
		exposures:   map[string]*Exposure{},
		plans:       map[int]*Plan{},
		idempotency: map[string]*idempotencyRecord{},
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

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"unicode/utf8"
)

// objectFields parses a JSON object into raw fields, rejecting non-objects.
func objectFields(raw json.RawMessage) (map[string]json.RawMessage, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		return nil, errors.New("expected a JSON object")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(t, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func parseArray(raw json.RawMessage) ([]json.RawMessage, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '[' {
		return nil, errors.New("expected a JSON array")
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(t, &arr); err != nil {
		return nil, err
	}
	return arr, nil
}

// checkFields rejects any field not in allowed.
func checkFields(m map[string]json.RawMessage, allowed ...string) error {
	set := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		set[a] = true
	}
	for k := range m {
		if !set[k] {
			return fmt.Errorf("unknown field %q", k)
		}
	}
	return nil
}

func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// Days are non-negative JSON integers, and §1 requires all arithmetic to be
// exact. The service stores days and fix-by days in int64. An accepted day must
// therefore be small enough that opened_day + 180 (the longest fix-by band in
// §9) still fits in int64 without wrapping. This is the only bound on day;
// there is no smaller "safe JSON" cap such as 2^53.
const (
	maxDay int64 = (1<<63 - 1) - 180
	maxInt int64 = int64(^uint(0) >> 1)
)

func validDay(d int) bool {
	return d >= 0 && int64(d) <= maxDay
}

func validDay64(d int64) bool {
	return d >= 0 && d <= maxDay
}

// parseInteger parses a JSON integer literal (digits only, no sign, no
// fraction, no exponent). Anything else, including values beyond int64, is an
// error.
func parseInteger(raw json.RawMessage) (int64, error) {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 {
		return 0, errors.New("expected an integer")
	}
	for _, b := range s {
		if b < '0' || b > '9' {
			return 0, fmt.Errorf("expected an integer, got %q", string(s))
		}
	}
	v, err := strconv.ParseInt(string(s), 10, 64)
	if err != nil {
		return 0, errors.New("integer out of range")
	}
	return v, nil
}

// parseStrictInt parses the canonical decimal integer syntax used in query
// parameters: digits only, no sign, no whitespace, no leading zeros except
// "0" itself, and within int64. The endpoint bounds (e.g. limit 1..500) are
// checked by the caller.
func parseStrictInt(s string) (int64, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	for _, b := range []byte(s) {
		if b < '0' || b > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func requireString(m map[string]json.RawMessage, key string) (string, error) {
	raw, ok := m[key]
	if !ok {
		return "", fmt.Errorf("missing field %q", key)
	}
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '"' {
		return "", fmt.Errorf("field %q must be a string", key)
	}
	var s string
	if err := json.Unmarshal(t, &s); err != nil {
		return "", err
	}
	return s, nil
}

func requireInt(m map[string]json.RawMessage, key string) (int, error) {
	raw, ok := m[key]
	if !ok {
		return 0, fmt.Errorf("missing field %q", key)
	}
	v, err := parseInteger(raw)
	if err != nil {
		return 0, fmt.Errorf("field %q: %v", key, err)
	}
	if v > maxInt {
		return 0, fmt.Errorf("field %q: integer out of range", key)
	}
	return int(v), nil
}

// requireDay parses a day field and enforces §3's non-negative integer domain
// plus the int64 fix-by overflow bound.
func requireDay(m map[string]json.RawMessage, key string) (int, error) {
	raw, ok := m[key]
	if !ok {
		return 0, fmt.Errorf("missing field %q", key)
	}
	v, err := parseInteger(raw)
	if err != nil {
		return 0, fmt.Errorf("field %q: %v", key, err)
	}
	if !validDay64(v) || v > maxInt {
		return 0, fmt.Errorf("field %q: day out of range", key)
	}
	return int(v), nil
}

func optionalInt(m map[string]json.RawMessage, key string) (int, bool, error) {
	raw, ok := m[key]
	if !ok {
		return 0, false, nil
	}
	v, err := parseInteger(raw)
	if err != nil {
		return 0, true, fmt.Errorf("field %q: %v", key, err)
	}
	if v > maxInt {
		return 0, true, fmt.Errorf("field %q: integer out of range", key)
	}
	return int(v), true, nil
}

// parseWindows parses a non-empty list of distinct integers 0..6.
func parseWindows(raw json.RawMessage) ([]int, error) {
	arr, err := parseArray(raw)
	if err != nil {
		return nil, err
	}
	if len(arr) == 0 {
		return nil, errors.New("windows must be non-empty")
	}
	seen := map[int64]bool{}
	windows := make([]int, 0, len(arr))
	for _, w := range arr {
		v, err := parseInteger(w)
		if err != nil {
			return nil, errors.New("windows must be integers")
		}
		if v < 0 || v > 6 {
			return nil, errors.New("windows must be between 0 and 6")
		}
		if seen[v] {
			return nil, errors.New("windows must be distinct")
		}
		seen[v] = true
		windows = append(windows, int(v))
	}
	return windows, nil
}

func nullableVersion(m map[string]json.RawMessage, key string) (*string, error) {
	raw, ok := m[key]
	if !ok {
		return nil, fmt.Errorf("missing field %q", key)
	}
	if isNull(raw) {
		return nil, nil
	}
	s, err := requireString(m, key)
	if err != nil {
		return nil, err
	}
	if !isValidVersion(s) {
		return nil, fmt.Errorf("field %q is not a valid version", key)
	}
	return &s, nil
}

func parseRange(raw json.RawMessage) (Range, error) {
	m, err := objectFields(raw)
	if err != nil {
		return Range{}, err
	}
	if err := checkFields(m, "introduced", "fixed"); err != nil {
		return Range{}, err
	}
	introduced, err := nullableVersion(m, "introduced")
	if err != nil {
		return Range{}, err
	}
	fixed, err := nullableVersion(m, "fixed")
	if err != nil {
		return Range{}, err
	}
	if introduced != nil && fixed != nil && compareVersions(*introduced, *fixed) >= 0 {
		return Range{}, errors.New("introduced must be older than fixed")
	}
	return Range{introduced, fixed}, nil
}

func parseRanges(raw json.RawMessage) ([]Range, error) {
	arr, err := parseArray(raw)
	if err != nil {
		return nil, err
	}
	if len(arr) < 1 || len(arr) > 10 {
		return nil, errors.New("ranges must have 1 to 10 entries")
	}
	ranges := make([]Range, 0, len(arr))
	for _, r := range arr {
		pr, err := parseRange(r)
		if err != nil {
			return nil, err
		}
		ranges = append(ranges, pr)
	}
	return ranges, nil
}

func parsePackages(raw json.RawMessage) ([]PackageVersion, error) {
	arr, err := parseArray(raw)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	packages := make([]PackageVersion, 0, len(arr))
	for _, praw := range arr {
		m, err := objectFields(praw)
		if err != nil {
			return nil, err
		}
		if err := checkFields(m, "package", "version"); err != nil {
			return nil, err
		}
		pkg, err := requireString(m, "package")
		if err != nil {
			return nil, err
		}
		if !packageNameRe.MatchString(pkg) {
			return nil, fmt.Errorf("invalid package name %q", pkg)
		}
		ver, err := requireString(m, "version")
		if err != nil {
			return nil, err
		}
		if !isValidVersion(ver) {
			return nil, fmt.Errorf("invalid version %q", ver)
		}
		if seen[pkg] {
			return nil, fmt.Errorf("package %q listed twice", pkg)
		}
		seen[pkg] = true
		packages = append(packages, PackageVersion{pkg, ver})
	}
	sort.Slice(packages, func(i, j int) bool {
		return packages[i].Package < packages[j].Package
	})
	return packages, nil
}

// ---- endpoint body validators ----

func validateReleaseBody(m map[string]json.RawMessage) (string, string, int, error) {
	if err := checkFields(m, "package", "version", "day"); err != nil {
		return "", "", 0, err
	}
	pkg, err := requireString(m, "package")
	if err != nil {
		return "", "", 0, err
	}
	if !packageNameRe.MatchString(pkg) {
		return "", "", 0, fmt.Errorf("invalid package name %q", pkg)
	}
	ver, err := requireString(m, "version")
	if err != nil {
		return "", "", 0, err
	}
	if !isValidVersion(ver) {
		return "", "", 0, fmt.Errorf("invalid version %q", ver)
	}
	day, err := requireDay(m, "day")
	if err != nil {
		return "", "", 0, err
	}
	return pkg, ver, day, nil
}

func validateAdvisoryBody(m map[string]json.RawMessage) (*Advisory, error) {
	if err := checkFields(m, "advisory_id", "package", "ranges", "severity", "likelihood", "day"); err != nil {
		return nil, err
	}
	id, err := requireString(m, "advisory_id")
	if err != nil {
		return nil, err
	}
	if !idRe.MatchString(id) {
		return nil, fmt.Errorf("invalid advisory_id %q", id)
	}
	pkg, err := requireString(m, "package")
	if err != nil {
		return nil, err
	}
	if !packageNameRe.MatchString(pkg) {
		return nil, fmt.Errorf("invalid package name %q", pkg)
	}
	rangesRaw, ok := m["ranges"]
	if !ok {
		return nil, errors.New("missing field \"ranges\"")
	}
	ranges, err := parseRanges(rangesRaw)
	if err != nil {
		return nil, err
	}
	severity, err := requireInt(m, "severity")
	if err != nil {
		return nil, err
	}
	if severity < 0 || severity > 100 {
		return nil, errors.New("severity must be between 0 and 100")
	}
	likelihood, err := requireInt(m, "likelihood")
	if err != nil {
		return nil, err
	}
	if likelihood < 0 || likelihood > 1000 {
		return nil, errors.New("likelihood must be between 0 and 1000")
	}
	day, err := requireDay(m, "day")
	if err != nil {
		return nil, err
	}
	return &Advisory{
		AdvisoryID:   id,
		Package:      pkg,
		Ranges:       ranges,
		Severity:     severity,
		Likelihood:   likelihood,
		PublishedDay: day,
		ExploitedDay: nil,
	}, nil
}

func validateExploitedBody(m map[string]json.RawMessage) (int, error) {
	if err := checkFields(m, "day"); err != nil {
		return 0, err
	}
	return requireDay(m, "day")
}

func validateScanBody(m map[string]json.RawMessage) (int, []PackageVersion, error) {
	if err := checkFields(m, "day", "packages"); err != nil {
		return 0, nil, err
	}
	day, err := requireDay(m, "day")
	if err != nil {
		return 0, nil, err
	}
	pkgsRaw, ok := m["packages"]
	if !ok {
		return 0, nil, errors.New("missing field \"packages\"")
	}
	pkgs, err := parsePackages(pkgsRaw)
	if err != nil {
		return 0, nil, err
	}
	return day, pkgs, nil
}

func validateChangeBody(m map[string]json.RawMessage) (int, *int, []int, error) {
	if err := checkFields(m, "day", "criticality", "windows"); err != nil {
		return 0, nil, nil, err
	}
	day, err := requireDay(m, "day")
	if err != nil {
		return 0, nil, nil, err
	}
	var crit *int
	if v, present, err := optionalInt(m, "criticality"); err != nil {
		return 0, nil, nil, err
	} else if present {
		if v < 1 || v > 5 {
			return 0, nil, nil, errors.New("criticality must be between 1 and 5")
		}
		crit = &v
	}
	var windows []int
	if raw, ok := m["windows"]; ok {
		ws, err := parseWindows(raw)
		if err != nil {
			return 0, nil, nil, err
		}
		windows = ws
	}
	if crit == nil && windows == nil {
		return 0, nil, nil, errors.New("a change must carry criticality or windows")
	}
	return day, crit, windows, nil
}

func validateTokenBody(m map[string]json.RawMessage) (*string, *string, string, int, error) {
	if err := checkFields(m, "role", "team_id", "token", "day"); err != nil {
		return nil, nil, "", 0, err
	}
	_, hasRole := m["role"]
	_, hasTeam := m["team_id"]
	if hasRole == hasTeam {
		return nil, nil, "", 0, errors.New("body must name exactly one of role or team_id")
	}
	var role *string
	var teamID *string
	if hasRole {
		r, err := requireString(m, "role")
		if err != nil {
			return nil, nil, "", 0, err
		}
		if r != "feed" && r != "scanner" {
			return nil, nil, "", 0, errors.New("role must be feed or scanner")
		}
		role = &r
	} else {
		t, err := requireString(m, "team_id")
		if err != nil {
			return nil, nil, "", 0, err
		}
		if !idRe.MatchString(t) {
			return nil, nil, "", 0, fmt.Errorf("invalid team_id %q", t)
		}
		teamID = &t
	}
	token, err := requireString(m, "token")
	if err != nil {
		return nil, nil, "", 0, err
	}
	if token == "" {
		return nil, nil, "", 0, errors.New("token must be non-empty")
	}
	day, err := requireDay(m, "day")
	if err != nil {
		return nil, nil, "", 0, err
	}
	return role, teamID, token, day, nil
}

func validatePlanBody(m map[string]json.RawMessage) (int, int, error) {
	if err := checkFields(m, "day", "slots"); err != nil {
		return 0, 0, err
	}
	day, err := requireDay(m, "day")
	if err != nil {
		return 0, 0, err
	}
	slots, err := requireInt(m, "slots")
	if err != nil {
		return 0, 0, err
	}
	if slots < 0 || slots > 1000 {
		return 0, 0, errors.New("slots must be between 0 and 1000")
	}
	return day, slots, nil
}

func validateIdempotencyKey(key string) error {
	if key == "" || utf8.RuneCountInString(key) > 200 {
		return errors.New("missing or invalid Idempotency-Key header")
	}
	return nil
}

// validateResetBody validates the §4 reset document.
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
	// §4 requires ids and tokens to be unique non-empty strings. Each kind of
	// id has its own namespace (team ids, deployment ids, advisory ids), while
	// every bearer token shares one token namespace across all callers. A
	// team_id may therefore equal a deployment_id, and an id may equal a
	// token; later POST /tokens and POST /advisories likewise only enforce
	// uniqueness inside their own namespace.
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

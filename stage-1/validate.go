package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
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

// parseInteger parses a JSON integer literal (digits only, no sign, no
// fraction, no exponent). Anything else is an error.
func parseInteger(raw json.RawMessage) (int64, error) {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 {
		return 0, errors.New("expected an integer")
	}
	for i, b := range s {
		if b < '0' || b > '9' {
			return 0, fmt.Errorf("expected an integer, got %q", string(s[i]))
		}
	}
	v, err := strconv.ParseInt(string(s), 10, 64)
	if err != nil {
		return 0, errors.New("integer out of range")
	}
	return v, nil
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
	day, err := requireInt(m, "day")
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
	day, err := requireInt(m, "day")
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
	return requireInt(m, "day")
}

func validateScanBody(m map[string]json.RawMessage) (int, []PackageVersion, error) {
	if err := checkFields(m, "day", "packages"); err != nil {
		return 0, nil, err
	}
	day, err := requireInt(m, "day")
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
	day, err := requireInt(m, "day")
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
	day, err := requireInt(m, "day")
	if err != nil {
		return nil, nil, "", 0, err
	}
	return role, teamID, token, day, nil
}

func validatePlanBody(m map[string]json.RawMessage) (int, int, error) {
	if err := checkFields(m, "day", "slots"); err != nil {
		return 0, 0, err
	}
	day, err := requireInt(m, "day")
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

package main

import "regexp"

// A version is MAJOR.MINOR.PATCH: three non-negative integers of at most 9
// digits each, no leading zero (0 itself allowed), nothing else.
var versionRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

var packageNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

var idRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

func isValidVersion(s string) bool {
	return versionRe.MatchString(s)
}

type version [3]int

// parseVersion parses a string already known to be a valid version.
func parseVersion(s string) version {
	var v version
	idx := 0
	for part := 0; part < 3; part++ {
		n := 0
		for idx < len(s) && s[idx] != '.' {
			n = n*10 + int(s[idx]-'0')
			idx++
		}
		v[part] = n
		idx++ // skip '.'
	}
	return v
}

func compareParsed(a, b version) int {
	for i := 0; i < 3; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

// compareVersions returns -1 if a < b, 0 if a == b, 1 if a > b.
func compareVersions(a, b string) int {
	return compareParsed(parseVersion(a), parseVersion(b))
}

// contains reports whether v is inside the range.
func (r Range) contains(v string) bool {
	return r.containsParsed(parseVersion(v))
}

func (r Range) containsParsed(v version) bool {
	if r.Introduced != nil && compareParsed(v, parseVersion(*r.Introduced)) < 0 {
		return false
	}
	if r.Fixed != nil && compareParsed(v, parseVersion(*r.Fixed)) >= 0 {
		return false
	}
	return true
}

func (a *Advisory) containsVersion(v string) bool {
	for _, r := range a.Ranges {
		if r.contains(v) {
			return true
		}
	}
	return false
}

// parsedRange is a range with pre-parsed bounds for hot loops.
type parsedRange struct {
	hasIntro bool
	intro    version
	hasFixed bool
	fixed    version
}

func parseAdvisoryRanges(a *Advisory) []parsedRange {
	out := make([]parsedRange, len(a.Ranges))
	for i, r := range a.Ranges {
		if r.Introduced != nil {
			out[i].hasIntro = true
			out[i].intro = parseVersion(*r.Introduced)
		}
		if r.Fixed != nil {
			out[i].hasFixed = true
			out[i].fixed = parseVersion(*r.Fixed)
		}
	}
	return out
}

func inParsedRanges(rs []parsedRange, v version) bool {
	for _, r := range rs {
		if r.hasIntro && compareParsed(v, r.intro) < 0 {
			continue
		}
		if r.hasFixed && compareParsed(v, r.fixed) >= 0 {
			continue
		}
		return true
	}
	return false
}

// fixBy returns the fix-by day for an exposure opening on openedDay.
func fixBy(severity, openedDay int) int {
	switch {
	case severity >= 90:
		return openedDay + 7
	case severity >= 70:
		return openedDay + 30
	case severity >= 40:
		return openedDay + 90
	default:
		return openedDay + 180
	}
}

func windowIncludes(windows []int, day int) bool {
	m := day % 7
	for _, w := range windows {
		if w == m {
			return true
		}
	}
	return false
}

package main

import (
	"regexp"
	"strconv"
	"strings"
)

// A version is MAJOR.MINOR.PATCH: three non-negative integers of at most 9
// digits each, no leading zero (0 itself allowed), nothing else.
var versionRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

var packageNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

var idRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

func isValidVersion(s string) bool {
	return versionRe.MatchString(s)
}

type version [3]int

func parseVersion(s string) version {
	parts := strings.Split(s, ".")
	a, _ := strconv.Atoi(parts[0])
	b, _ := strconv.Atoi(parts[1])
	c, _ := strconv.Atoi(parts[2])
	return version{a, b, c}
}

// compareVersions returns -1 if a < b, 0 if a == b, 1 if a > b.
func compareVersions(a, b string) int {
	pa := parseVersion(a)
	pb := parseVersion(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

// contains reports whether v is inside the range.
func (r Range) contains(v string) bool {
	if r.Introduced != nil && compareVersions(v, *r.Introduced) < 0 {
		return false
	}
	if r.Fixed != nil && compareVersions(v, *r.Fixed) >= 0 {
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

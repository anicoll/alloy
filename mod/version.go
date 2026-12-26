package mod

import (
	"cmp"
	"regexp"
	"strings"
	"time"
)

// A version is vMAJOR.MINOR.PATCH with an optional -pre.release. There is no
// build metadata, so two versions that compare equal are the same text.
var versionSyntax = regexp.MustCompile(`^v(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

// A pseudo-version names a commit that has no tag.
var pseudoSyntax = regexp.MustCompile(`^v\d+\.0\.0-(\d{14})-([0-9a-f]{12})$`)

const pseudoTime = "20060102150405"

// ValidVersion reports whether v is a version.
func ValidVersion(v string) bool { return len(v) <= 128 && versionSyntax.MatchString(v) }

// Compare orders two valid versions as semantic versioning does.
func Compare(a, b string) int {
	x, y := versionSyntax.FindStringSubmatch(a), versionSyntax.FindStringSubmatch(b)
	for i := 1; i <= 3; i++ {
		if c := compareNumbers(x[i], y[i]); c != 0 {
			return c
		}
	}
	p, q := x[4], y[4]
	switch {
	case p == q:
		return 0
	case p == "": // a release is after its pre-releases
		return 1
	case q == "":
		return -1
	}
	s, t := strings.Split(p, "."), strings.Split(q, ".")
	for i := 0; i < len(s) && i < len(t); i++ {
		m, n := isNumber(s[i]), isNumber(t[i])
		var c int
		switch {
		case m && n:
			c = compareNumbers(s[i], t[i])
		case m:
			c = -1
		case n:
			c = 1
		default:
			c = strings.Compare(s[i], t[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(s), len(t))
}

func isNumber(s string) bool { return strings.Trim(s, "0123456789") == "" }

func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return cmp.Compare(len(a), len(b))
	}
	return strings.Compare(a, b)
}

// major is the "v2" of v2.1.0.
func major(v string) string { m, _, _ := strings.Cut(v, "."); return m }

// matches reports whether version v can be a version of the module at path:
// from version 2 on, the path ends in the major version.
func matches(path, v string) bool {
	_, suffix := splitMajor(path)
	if suffix == "" {
		return major(v) == "v0" || major(v) == "v1"
	}
	return major(v) == suffix
}

// pseudoVersion is the version of an untagged commit of the module at path.
func pseudoVersion(path string, t time.Time, commit string) string {
	_, m := splitMajor(path)
	if m == "" {
		m = "v0"
	}
	return m + ".0.0-" + t.UTC().Format(pseudoTime) + "-" + commit[:12]
}

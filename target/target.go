// Package target names the systems a program can be built for: linux or
// darwin, amd64 or arm64. A file name suffix selects one of them.
package target

import (
	"fmt"
	"runtime"
	"strings"
)

// Target is one system: an operating system and an architecture.
type Target struct{ OS, Arch string }

// All is every supported target, in this order.
var All = []Target{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}}

// Host is the target this compiler runs on.
func Host() Target { return Target{runtime.GOOS, runtime.GOARCH} }

var oses = map[string]bool{"linux": true, "darwin": true}
var arches = map[string]bool{"amd64": true, "arm64": true}

// Parse reads "", an OS, an architecture, or "os/arch". A missing part
// takes base's part. Only "/" separates the parts.
func Parse(s string, base Target) (Target, error) {
	if s == "" {
		return base, nil
	}
	parts := strings.Split(s, "/")
	if len(parts) > 2 {
		return Target{}, fmt.Errorf("unknown target %q: want linux or darwin, amd64 or arm64, or os/arch", s)
	}
	if len(parts) == 1 {
		switch {
		case oses[s]:
			return Target{s, base.Arch}, nil
		case arches[s]:
			return Target{base.OS, s}, nil
		}
		return Target{}, fmt.Errorf("unknown target %q: want linux or darwin, amd64 or arm64, or os/arch", s)
	}
	osPart, archPart := parts[0], parts[1]
	if osPart == "" && archPart == "" {
		return Target{}, fmt.Errorf("unknown target %q: want linux or darwin, amd64 or arm64, or os/arch", s)
	}
	if osPart != "" && !oses[osPart] {
		return Target{}, fmt.Errorf("unknown target %q: the operating system must be linux or darwin", s)
	}
	if archPart != "" && !arches[archPart] {
		return Target{}, fmt.Errorf("unknown target %q: the architecture must be amd64 or arm64", s)
	}
	t := base
	if osPart != "" {
		t.OS = osPart
	}
	if archPart != "" {
		t.Arch = archPart
	}
	return t, nil
}

// String is "os/arch", or "" for the zero Target.
func (t Target) String() string {
	switch {
	case t.OS != "" && t.Arch != "":
		return t.OS + "/" + t.Arch
	case t.OS != "":
		return t.OS
	default:
		return t.Arch
	}
}

// Constraint is what a file name suffix asks for; "" asks for nothing.
type Constraint struct{ OS, Arch string }

// suffixes, longest first, so _linux_arm64 wins over _linux.
var suffixes = []struct {
	suffix string
	c      Constraint
}{
	{"_linux_amd64", Constraint{"linux", "amd64"}},
	{"_linux_arm64", Constraint{"linux", "arm64"}},
	{"_darwin_amd64", Constraint{"darwin", "amd64"}},
	{"_darwin_arm64", Constraint{"darwin", "arm64"}},
	{"_amd64_linux", Constraint{"linux", "amd64"}},
	{"_arm64_linux", Constraint{"linux", "arm64"}},
	{"_amd64_darwin", Constraint{"darwin", "amd64"}},
	{"_arm64_darwin", Constraint{"darwin", "arm64"}},
	{"_linux", Constraint{"linux", ""}},
	{"_darwin", Constraint{"darwin", ""}},
	{"_amd64", Constraint{"", "amd64"}},
	{"_arm64", Constraint{"", "arm64"}},
}

// ConstraintOf reads a .alloy file name: its constraint and whether it is
// a test file. A name not ending in .alloy has neither. A suffix that is
// not listed, such as _windows, is an ordinary name.
func ConstraintOf(name string) (Constraint, bool) {
	base := name
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	if !strings.HasSuffix(base, ".alloy") {
		return Constraint{}, false
	}
	rawStem := strings.TrimSuffix(base, ".alloy")
	test := strings.HasSuffix(rawStem, "_test") && len(rawStem) > len("_test")
	stem := rawStem
	if test {
		stem = strings.TrimSuffix(stem, "_test")
	}
	for _, s := range suffixes {
		if len(stem) > len(s.suffix) && strings.HasSuffix(stem, s.suffix) {
			return s.c, test
		}
	}
	return Constraint{}, test
}

// Matches reports whether c allows t.
func (c Constraint) Matches(t Target) bool {
	return (c.OS == "" || c.OS == t.OS) && (c.Arch == "" || c.Arch == t.Arch)
}

// Label is "linux", "arm64", "linux/arm64" or "".
func (c Constraint) Label() string {
	switch {
	case c.OS != "" && c.Arch != "":
		return c.OS + "/" + c.Arch
	case c.OS != "":
		return c.OS
	default:
		return c.Arch
	}
}

// IsTest reports whether name is a _test.alloy file.
func IsTest(name string) bool {
	base := name
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	return strings.HasSuffix(base, "_test.alloy") && len(base) > len("_test.alloy")
}

// IsSource reports whether name is a .alloy file, tests included iff tests.
func IsSource(name string, tests bool) bool {
	base := name
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	return strings.HasSuffix(base, ".alloy") && (tests || !IsTest(base))
}

// Source reports whether the file name belongs to a build for t, counted
// as a test file iff tests. t nil matches every target.
func Source(name string, t *Target, tests bool) bool {
	if !strings.HasSuffix(name, ".alloy") {
		return false
	}
	c, test := ConstraintOf(name)
	if test && !tests {
		return false
	}
	if t == nil {
		return true
	}
	return c.Matches(*t)
}

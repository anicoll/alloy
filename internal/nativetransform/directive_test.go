package nativetransform

import (
	"regexp"
	"strings"
	"testing"
)

// Inserted statements have no positions, so free comments drift into the
// instrumented code; a misplaced directive fails the build (CF-001).
func TestCompilerDirectivesStayAttached(t *testing.T) {
	src := []byte(`//go:debug panicnil=1

package main

import _ "unsafe"

var sink int

//go:linkname nanotime runtime.nanotime
func nanotime() int64

//go:noinline
func consume(b []byte) { sink += len(b) }

//go:linkname later runtime.nanotime

func main() {
	b := make([]byte, 8)
	// ordinary comment
	consume(b)
	println(sink)
}
`)
	res := Transform(src, DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	if !strings.Contains(code, "//go:noinline\nfunc consume(") {
		t.Errorf("go:noinline left its function:\n%s", code)
	}
	if i := strings.Index(code, "//go:debug panicnil=1\n"); i < 0 || i > strings.Index(code, "\npackage main") {
		t.Errorf("go:debug must stay before the package clause:\n%s", code)
	}
	for _, d := range []string{"//go:linkname nanotime runtime.nanotime", "//go:linkname later runtime.nanotime"} {
		if n := strings.Count(code, d); n != 1 {
			t.Errorf("%q appears %d times:\n%s", d, n, code)
		}
	}
}

// A directive a blank line away from its declaration still applies to it.
func TestFreeDirectivesAreReattached(t *testing.T) {
	res := Transform([]byte(`//go:build go1.22

package main

//go:noinline

func who() {}

//go:nosplit

// doc
func other() {}

func main() {
	who()
}
`), DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	// Only blank lines and comments may separate a directive from its function.
	for _, want := range []string{`//go:noinline\n(\s|//.*\n)*func who\(\)`, `//go:nosplit\n(\s|//.*\n)*func other\(\)`} {
		if !regexp.MustCompile(want).MatchString(code) {
			t.Errorf("missing %q:\n%s", want, code)
		}
	}
	if i := strings.Index(code, "//go:build go1.22\n\n"); i != 0 {
		t.Errorf("go:build must head the file:\n%s", code)
	}
}

func TestHeaderDirectivesAreNotDuplicated(t *testing.T) {
	res := Transform([]byte("//go:debug panicnil=1\npackage main\n\nfunc main() {}\n"), DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	if n := strings.Count(string(res.Code), "//go:debug"); n != 1 {
		t.Errorf("go:debug appears %d times:\n%s", n, res.Code)
	}
}

// An embed that cannot be carried over would give an empty value.
func TestUnpreservableEmbedFails(t *testing.T) {
	res := Transform([]byte("package main\n\nfunc main() {\n\t//go:embed data.txt\n\tb := 1\n\t_ = b\n}\n"), DefaultOptions())
	if len(res.Errors) == 0 {
		t.Errorf("want an error:\n%s", res.Code)
	}
}

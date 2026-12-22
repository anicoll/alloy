package nativetransform

import (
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

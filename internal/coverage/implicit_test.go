package coverage_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/load"
)

const implicitCoverageSrc = `package main

var (
	sink  any
	fsink func() int
	bsink []byte
	nsink int
)

//go:noinline
func look(v any) {
	if s, ok := v.(string); ok {
		nsink = len(s)
	}
}

//go:noinline
func apply(f func() int) { nsink = f() }

func run(n int, src []byte) {
	fsink = func() int { return n }
	apply(func() int { return n + 1 })
	gone := func() int { return n + 2 }
	nsink = gone()
	sink = n
	look(n + 2)
	bsink = append(bsink, src...)
	bsink = append(bsink, src[0], src[0])
	for i := 0; i < n; i++ {
		bsink = append(make([]byte, n), src...)
	}
}

func main() { run(300, []byte("x")) }
`

// TestCoverageImplicitAllocations: closures, boxing and append growth get
// profile cost, the compiler's stack verdict keeps an operation out of the
// join, and a line holding an analysed site and an implicit one is ambiguous
// (issue #147).
func TestCoverageImplicitAllocations(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{"go.mod": "module example.com/implicit\n\ngo 1.23\n", "main.go": implicitCoverageSrc} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	lineOf := func(text string) int {
		for i, l := range strings.Split(implicitCoverageSrc, "\n") {
			if strings.Contains(l, text) {
				return i + 1
			}
		}
		t.Fatalf("no line holds %q", text)
		return 0
	}
	lines := map[string]int{
		"escaping closure": lineOf("fsink = func()"),
		"local closure":    lineOf("apply(func()"),
		"escaping boxing":  lineOf("sink = n"),
		"local boxing":     lineOf("look(n + 2)"),
		"append":           lineOf("append(bsink, src...)"),
		"make and append":  lineOf("append(make("),
		"inlined closure":  lineOf("gone := func()"),
		"element append":   lineOf("src[0], src[0]"),
	}
	var samples []sampleSpec
	for _, line := range lines {
		samples = append(samples, sampleSpec{function: "main.run", file: filepath.Join(dir, "main.go"), line: line, objects: 1, bytes: 100})
	}
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{ProfilePath: writeProfile(t, samples), EscapePath: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Implicit == nil {
		t.Fatal("no implicit inventory")
	}
	byLine := map[int]coverage.ImplicitAttribution{}
	for _, s := range rep.Implicit.Sites {
		_, rest, _ := strings.Cut(s.Position, "main.go:")
		for name, line := range lines {
			if strings.HasPrefix(rest, itoaColon(line)) {
				byLine[lines[name]] = s
			}
		}
	}
	for name, want := range map[string]struct {
		escape string
		bytes  int64
	}{
		"escaping closure": {coverage.ImplicitHeap, 100},
		"local closure":    {coverage.ImplicitStack, 0},
		"escaping boxing":  {coverage.ImplicitUnverified, 100},
		// SSA gives this conversion no position, so no diagnostic on its
		// line is known to be about it.
		"local boxing":    {coverage.ImplicitUnverified, 100},
		"append":          {coverage.ImplicitHeap, 100},
		"make and append": {coverage.ImplicitHeap, 0},
		// The compiler says nothing about a closure it inlines away, so
		// it is not claimed as either; a sample would still join it.
		"inlined closure": {coverage.ImplicitUnverified, 100},
		// The argument array SSA builds for these elements is never
		// allocated, so the growth is not ambiguous with it.
		"element append": {coverage.ImplicitHeap, 100},
	} {
		got := byLine[lines[name]]
		if got.Escape != want.escape || got.Bytes != want.bytes {
			t.Errorf("%s: %s escape=%s bytes=%d (%v), want escape=%s bytes=%d",
				name, got.ID, got.Escape, got.Bytes, got.Diagnostics, want.escape, want.bytes)
		}
	}
	if rep.AmbiguousBytes != 100 {
		t.Errorf("ambiguous bytes = %d, want 100 (the make and append line)", rep.AmbiguousBytes)
	}
	// The stack-kept closure's sample stays visible as unmatched.
	if rep.UnmatchedBytes != 100 {
		t.Errorf("unmatched bytes = %d, want 100", rep.UnmatchedBytes)
	}
	var implicit, explicit int64
	for _, s := range rep.Implicit.Summary {
		implicit += s.Bytes
	}
	for _, s := range rep.SiteAttributions {
		explicit += s.Bytes
	}
	if total := implicit + explicit + rep.AmbiguousBytes + rep.UnmatchedBytes; total != rep.Profile.AllocBytes {
		t.Errorf("parts sum to %d, profile holds %d", total, rep.Profile.AllocBytes)
	}
}

func itoaColon(n int) string { return strconv.Itoa(n) + ":" }

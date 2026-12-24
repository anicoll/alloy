package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	suggestpkg "github.com/anicoll/alloy/internal/suggest"
)

// linesSource has one allocating statement per function, spread over lines.
// A comment "site" marks the line of a site and "cost" the line that the
// compiler charges, if it is another one.
const linesSource = `package main

import (
	"os"
	"runtime"
	"runtime/pprof"
)

type field struct{ k, v string }

type logger struct{ f []field }

var (
	fields []field
	size   = 64
	fn     func() int
	table  map[string]int
	ptr    *field
	done   = make(chan int)
)

//go:noinline
func keep(fs ...field) { fields = fs }

//go:noinline
func (l *logger) with(fs ...field) *logger { fields = fs; return l }

func variadic() {
	keep( // cost variadic
		field{"a", "b"},
		field{"c", "d"},
	) // site variadic
}

func nested() {
	func() {
		keep( // cost nested.func1
			field{"a", "b"},
		) // site nested.func1
	}()
}

func chained(l *logger) {
	l.
		with( // cost chained
			field{"a", "b"},
		). // site chained
		with()
}

func made() {
	fields = make( // site made
		[]field,
		size,
	)
}

func literal() {
	ptr =
		&field{ // site literal
			"a",
			"b",
		}
}

func closure(n int) {
	fn =
		func() int { // implicit closure
			return n
		}
}

func spread() {
	keep(
		[]field{ // site spread
			{"a", "b"},
		}...,
	)
}

func deferred() {
	defer keep(
		field{"a", "b"},
	) // free deferred
}

// The deferred slice is charged to the line of the return, so the cost there
// is not only that of returned.
func returned() int {
	defer keep(
		field{"a", "b"},
	)
	return count(
		field{"a", "b"},
	) // free returned
}

// A panic runs the deferred call at the line that panics.
func panicked(s []int) {
	defer func() { recover() }()
	defer keep(
		field{"a", "b"},
	)
	keep(field{string(rune(s[size])), "b"},
		field{"c", "d"},
	) // free panicked
}

func generic[F ~func(...field)](f F) int {
	defer f(field{"a", "b"})
	return count(
		field{"a", "b"},
	) // free generic
}

//go:noinline
func count(fs ...field) int { fields = fs; return len(fs) }

func spawned() {
	go signal(
		field{"a", "b"},
	) // free spawned
	<-done
}

//go:noinline
func signal(fs ...field) { fields = fs; done <- 1 }

func main() {
	runtime.MemProfileRate = 1
	l := &logger{}
	for i := 0; i < 200; i++ {
		variadic()
		nested()
		chained(l)
		made()
		literal()
		closure(i)
		spread()
		deferred()
		returned()
		spawned()
		panicked(nil)
		generic(keep)
	}
	writeProfile()
}
` + writeProfile

// markedLines returns the line of each "// <kind> <function>" comment.
func markedLines(src, kind string) map[string]int {
	out := map[string]int{}
	for i, line := range strings.Split(src, "\n") {
		if _, fn, ok := strings.Cut(line, "// "+kind+" "); ok {
			out[fn] = i + 1
		}
	}
	return out
}

// The compiler and go/ssa do not agree on the line of every statement that
// spans several (#188). The build and the profile here are real.
func TestSuggestCostsStatementsOverSeveralLines(t *testing.T) {
	dir := writeTree(t, map[string]string{"main.go": linesSource})
	prof := realProfile(t, dir)
	rep := suggestJSON(t, dir, "-profile="+prof, "-top=100", ".")

	costs := markedLines(linesSource, "cost")
	for fn, line := range markedLines(linesSource, "site") {
		found := false
		for _, s := range rep.Suggestions {
			short := s.Function[strings.LastIndexByte(s.Function, '/')+1:]
			if strings.TrimPrefix(short, "m.") != strings.Replace(fn, ".func", "$", 1) || !strings.Contains(s.Position, fmt.Sprintf("main.go:%d:", line)) {
				continue
			}
			found = true
			if s.Cost.Objects < 200 || s.Attribution != "exact" {
				t.Errorf("%s: %d objects (%s), want 200 exact", fn, s.Cost.Objects, s.Attribution)
			}
			if s.ProfileLine != costs[fn] {
				t.Errorf("%s: profile line %d, want %d", fn, s.ProfileLine, costs[fn])
			}
		}
		if !found {
			t.Errorf("%s: no site at line %d", fn, line)
		}
	}

	// The profile does not say what these cost.
	for fn, line := range markedLines(linesSource, "free") {
		i := slices.IndexFunc(rep.Suggestions, func(s suggestpkg.Suggestion) bool {
			return strings.Contains(s.Position, fmt.Sprintf("main.go:%d:", line))
		})
		if i < 0 {
			t.Errorf("%s: no site at line %d", fn, line)
		} else if s := rep.Suggestions[i]; s.Cost.Objects != 0 || s.ProfileLine != 0 {
			t.Errorf("%s: %d objects, profile line %d, want neither", fn, s.Cost.Objects, s.ProfileLine)
		}
	}
	line := markedLines(linesSource, "implicit")["closure"]
	if !slices.ContainsFunc(rep.Implicit, func(s suggestpkg.ImplicitSuggestion) bool {
		return strings.Contains(s.Position, fmt.Sprintf("main.go:%d:", line)) && s.Cost.Objects == 200
	}) {
		t.Errorf("no closure of 200 objects at line %d in %+v", line, rep.Implicit)
	}

	// A reader of the profile has its line, not the one of the site.
	stdout, stderr, code := runAlloy(t, dir, nil, "explain", "-profile="+prof, fmt.Sprintf("-site=main.go:%d", costs["variadic"]), ".")
	if want := fmt.Sprintf("profile line  %d ", costs["variadic"]); code != 0 || !strings.Contains(stdout, want) {
		t.Errorf("explain exit=%d, want %q in\n%s%s", code, want, stdout, stderr)
	}
}

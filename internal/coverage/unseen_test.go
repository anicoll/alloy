package coverage_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/load"
)

// Every function allocates b, whose lifetime ends in the function, beside
// something the compiler moves to the heap without saying so at its
// declaration, or that is no site of its own. A heap profile gives one figure
// for the line marked with the function's name.
var unseenSource = strings.ReplaceAll(`package main

type T struct{ a [64]int }
type H [1 << 18]int

var (
	keep []*T
	tot  int
	huge H
	last any
	ids  = []int{1, 2}
)

func leak(x T) int { keep = append(keep, &x); return 1 }

func result() (r T) { keep = append(keep, &r); return }

func huger() H { return H{} }

func index(x H) int { return x[tot] }

func each(yield func(int) bool) { _ = yield(1) && yield(2) }

func Closure(n int) {
	func() {
		x, b := T{}, make([]byte, n) // Closure$1
		b[0] = 1
		tot += int(b[0])
		keep = append(keep, &x)
	}()
}

func Shadowed(n int) {
	func() {
		y, b := T{}, make([]byte, n) // Shadowed$1
		b[0] = 1
		tot += int(b[0])
		{
			y := y.a[0]
			tot += y
		}
		keep = append(keep, &y)
	}()
}

func LongLine(n int) {
	/*PAD*/ z, b := T{}, make([]byte, n) // LongLine
	b[0] = 1
	tot += int(b[0])
	keep = append(keep, &z)
}

func TypeSwitch(v any, n int) {
	switch v := v.(type) {
	case T: b := make([]byte, n); b[0] = 1; tot += int(b[0]); keep = append(keep, &v) // TypeSwitch
	}
}

func RangeFunc(n int) {
	for id := range each {
		r, b := T{}, make([]byte, n) // RangeFunc$1
		b[0] = byte(id)
		tot += int(b[0])
		keep = append(keep, &r)
	}
}

func Reserved(n int) {
	func() {
		complit, b := T{}, make([]byte, n) // Reserved$1
		b[0] = 1
		tot += int(b[0])
		keep = append(keep, &complit)
	}()
}

func Param(n int) {
	b, v := make([]byte, n), leak(T{}) // Param
	b[0] = 1
	tot += int(b[0]) + v
}

func Result(n int) {
	b, v := make([]byte, n), result() // Result
	b[0] = 1
	tot += int(b[0]) + v.a[1]
}

type caller interface{ call(T) int }

type direct struct{}

func (direct) call(x T) int { keep = append(keep, &x); return 1 }

func Interface(n int) {
	var c caller = direct{}
	b, v := make([]byte, n), c.call(T{}) // Interface
	b[0] = 1
	tot += int(b[0]) + v
}

func Generic(n int) {
	b, v := make([]byte, n), leakAny(T{}) // Generic
	b[0] = 1
	tot += int(b[0]) + v
}

func leakAny[P any](x P) int { last = &x; return 1 }

func Large(n int) {
	big, b := H{}, make([]byte, n) // Large
	b[0] = 1
	big[n] = int(b[0])
	tot += big[n+1]
}

func LargeCopy(n int) {
	old, b := huge, make([]byte, n) // LargeCopy
	b[0] = 1
	tot += int(b[0])
	huge = old
}

func LargeCall(n int) {
	b, v := make([]byte, n), index(huger()) // LargeCall
	b[0] = 1
	tot += int(b[0]) + v
}

func Alone(n int) {
	c, b := T{}, make([]byte, n) // Alone
	b[0] = 1
	c.a[n&7] = 1
	tot += int(b[0]) + c.a[n&3]
}

func main() {
	Closure(100)
	Shadowed(100)
	LongLine(100)
	TypeSwitch(T{}, 100)
	RangeFunc(100)
	Reserved(100)
	Param(100)
	Result(100)
	Interface(100)
	Generic(100)
	Large(100)
	LargeCopy(100)
	LargeCall(100)
	Alone(100)
	println(tot, len(keep), len(ids))
}
`, "PAD", strings.Repeat("-", 260))

var unseenNames = []string{"Closure$1", "Shadowed$1", "LongLine", "TypeSwitch", "RangeFunc$1", "Reserved$1",
	"Param", "Result", "Interface", "Generic", "Large", "LargeCopy", "LargeCall"}

func markedLine(t *testing.T, src, mark string) int {
	t.Helper()
	for i, l := range strings.Split(src, "\n") {
		if strings.HasSuffix(l, "// "+mark) {
			return i + 1
		}
	}
	t.Fatalf("no line marked %s", mark)
	return 0
}

// The compiler moves a variable to the heap and says so at another position,
// or without a column, or about a variable of an inlined function that SSA
// does not show on the line. The bytes may be that variable's, so no lifetime
// takes them, with the compiler's messages or without.
func TestReclamationHeapVariableReportedElsewhere(t *testing.T) {
	t.Parallel()
	prog := loadSource(t, unseenSource)
	for _, escape := range []string{"auto", ""} {
		for _, name := range append([]string{"Alone"}, unseenNames...) {
			rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true, EscapePath: escape,
				ProfilePath: writeProfile(t, []sampleSpec{{function: "probe." + name, file: "main.go", line: markedLine(t, unseenSource, name), objects: 2, bytes: 100}})})
			if err != nil {
				t.Fatal(err)
			}
			rc := rep.Reclamation
			var sum int64
			for _, c := range rc.Primary {
				sum += c.Weight.Bytes
			}
			if sum != 100 || rc.Baseline.Bytes != 100 {
				t.Errorf("%s -escape=%q: classes add to %d, baseline %d, profile 100", name, escape, sum, rc.Baseline.Bytes)
			}
			for _, s := range rc.Sites {
				if s.Placement == coverage.PlacementCompilerStack && strings.HasSuffix(s.Function, "."+name) && s.PrimaryBlocker != "" && name != "Alone" {
					t.Errorf("%s: %s is said to be on the stack: %+v", name, s.Position, s)
				}
			}
			got := rc.CandidateRetirement.Bytes + rc.CandidateRetirementConditional.Bytes + rc.CandidateRetirementIncomplete.Bytes
			if name == "Alone" {
				// Nothing else on the line, and the neighbour stays where it is.
				if got != 100 {
					t.Errorf("Alone -escape=%q: %d bytes have a lifetime, want 100: %+v", escape, got, rc.AmbiguousLines)
				}
				continue
			}
			if got != 0 || classBytes(rc.Primary, coverage.ReclaimUnmatched) != 100 {
				t.Errorf("%s -escape=%q: %d bytes credited to a lifetime, %d unmatched: %+v", name, escape, got,
					classBytes(rc.Primary, coverage.ReclaimUnmatched), rc.AmbiguousLines)
			}
		}
	}
}

// The same program, run: whatever the profile holds, the classes add up to it
// and nothing that shares its line with a moved variable is credited.
func TestReclamationConservesARealProfile(t *testing.T) {
	t.Parallel()
	const run = `
	f, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	runtime.GC()
	if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
		panic(err)
	}
	f.Close()
}
`
	src := strings.Replace(unseenSource, "package main\n", "package main\n\nimport (\n\t\"os\"\n\t\"runtime\"\n\t\"runtime/pprof\"\n)\n", 1)
	src = strings.Replace(src, "func main() {\n", "func main() {\n\truntime.MemProfileRate = 1\n", 1)
	src = strings.TrimSuffix(src, "}\n") + run
	src = strings.Replace(src, "\tAlone(100)\n", "", 1)
	prog := loadSource(t, src)
	dir := t.TempDir()
	bin, prof := filepath.Join(dir, "probe"), filepath.Join(dir, "mem.prof")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = prog.Options.Dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := exec.Command(bin, prof).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(prof); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []load.ScopeMode{load.ScopeApplication, load.ScopeAll} {
		prog.Scope.Mode = scope
		rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true, EscapePath: "auto", ProfilePath: prof})
		if err != nil {
			t.Fatal(err)
		}
		rc := rep.Reclamation
		for name, rows := range map[string][]coverage.ClassWeight{"primary": rc.Primary, "evidence": rc.Evidence, "gc": rc.GCClasses} {
			var sum int64
			for _, c := range rows {
				sum += c.Weight.Bytes
			}
			if sum != rep.Profile.AllocBytes || rc.Baseline.Bytes != sum || sum == 0 {
				t.Errorf("%s: %s rows add to %d, baseline %d, profile %d", scope, name, sum, rc.Baseline.Bytes, rep.Profile.AllocBytes)
			}
		}
		for _, s := range rc.Sites {
			if s.Bytes > 0 && s.RetirementBoundary != "" && strings.HasPrefix(s.Function, "probe.") {
				t.Errorf("%s: credited %d bytes: %+v", scope, s.Bytes, s)
			}
		}
	}
}

// Each literal answers to its own message only: not to that of a neighbour of
// the same type, and with its own text when it has no elements.
func TestReclamationLiteralPlacement(t *testing.T) {
	t.Parallel()
	rc := buildReclamation(t, `package main

type T struct{ a int }

var (
	keep []*T
	tot  int
)

//go:noinline
func g(t T) int { return t.a }

//go:noinline
func Plain() {
	keep, tot = append(keep, &T{a: 1}), g(T{a: 2})
}

func Empty() {
	p, q := &T{a: 1}, &T{}
	keep = append(keep, p)
	tot += q.a
}

func Elided() {
	s := []*T{{a: 1}, {}}
	keep = append(keep, s[tot&1])
}

func main() {
	Plain()
	Empty()
	Elided()
	println(tot, len(keep))
}
`, coverage.Options{EscapePath: "auto"})
	got := map[string]string{}
	for _, s := range rc.Sites {
		if s.Placement != coverage.PlacementEliminated {
			got[s.Position[strings.LastIndex(s.Position, "main.go:"):]] = s.Placement
		}
	}
	for pos, want := range map[string]string{
		"main.go:15:29": coverage.PlacementCompilerHeap,
		"main.go:15:41": coverage.PlacementSSAGuess,
		"main.go:19:12": coverage.PlacementCompilerHeap,
		"main.go:19:22": coverage.PlacementCompilerStack,
		"main.go:25:12": coverage.PlacementCompilerHeap,
		"main.go:25:20": coverage.PlacementCompilerHeap,
	} {
		if got[pos] != want {
			t.Errorf("%s: %q, want %s in %v", pos, got[pos], want, got)
		}
	}
}

// A variable of more than 128 bytes is shared with the closure that captures
// it, not copied. And a guess that a site is on the stack does not survive
// profiled heap bytes: the bytes are unresolved, with a blocker.
func TestReclamationStackGuessWithBytesIsUnresolved(t *testing.T) {
	t.Parallel()
	const src = `package main

type big struct{ a [64]int }

var fs []func() int

func Whole(b big) {
	x := b
	fs = append(fs, func() int { y := x; return y.a[0] })
}

func Small(b int) {
	x := b
	fs = append(fs, func() int { return x })
}

func main() {
	Whole(big{})
	Small(1)
	println(len(fs))
}
`
	for _, c := range []struct {
		fn        string
		line      int
		placement string
	}{
		{"Whole", 8, coverage.PlacementUnknown},
		{"Small", 13, coverage.PlacementSSAGuess},
	} {
		guess := reclamationSite(t, buildReclamation(t, src, coverage.Options{}), c.fn)
		if !hasPlacement(guess, c.placement) {
			t.Errorf("%s without a profile: want %s in %+v", c.fn, c.placement, guess)
		}
		rc := buildReclamation(t, src, coverage.Options{ProfilePath: writeProfile(t, []sampleSpec{{function: "probe." + c.fn, file: "main.go", line: c.line, objects: 1, bytes: 512}})})
		if got := classBytes(rc.Primary, coverage.ReclaimUnresolved); got != 512 || rc.Baseline.Bytes != 512 {
			t.Errorf("%s: %d bytes unresolved of %d", c.fn, got, rc.Baseline.Bytes)
		}
		var blocked int64
		for _, b := range rc.Blockers {
			blocked += b.Weight.Bytes
		}
		if blocked != 512 {
			t.Errorf("%s: blockers cover %d of 512 bytes: %+v", c.fn, blocked, rc.Blockers)
		}
	}
}

func hasPlacement(sites []coverage.ReclamationSite, want string) bool {
	return slices.ContainsFunc(sites, func(s coverage.ReclamationSite) bool { return s.Placement == want })
}

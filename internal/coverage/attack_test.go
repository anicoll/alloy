package coverage_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/load"
)

// sourceLine is a line of a program of testdata/reclamation128_attack.
type sourceLine struct {
	file string
	line int
}

// attackDir copies the attack module to a directory of its own. Its files end
// in .txt because gofmt would break up the lines that hold several statements.
func attackDir(t *testing.T) string {
	t.Helper()
	src, dir := filepath.Join(repoRoot(t), "testdata", "reclamation128_attack"), t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources in %s: %v", src, err)
	}
	for _, f := range files {
		if err := os.Rename(f, strings.TrimSuffix(f, ".txt")); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// marks returns the lines of the program that end in "// name".
func marks(t *testing.T, dir, name string) map[sourceLine]bool {
	t.Helper()
	out := map[sourceLine]bool{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(text), "\n") {
			if strings.HasSuffix(l, "// "+name) {
				out[sourceLine{filepath.Base(f), i + 1}] = true
			}
		}
	}
	return out
}

// lineCost is what the profile alone says about a line.
type lineCost struct {
	made, live int64
	liveSizes  []int64
}

// runAttack builds a program of the attack module with flags, runs it, and
// returns its profile with the cost of each of its lines. The program collects
// twice before it writes the profile, so what is still in use is retained. This
// is the oracle. It knows nothing of the analysis.
func runAttack(t *testing.T, dir, program string, flags ...string) (string, map[sourceLine]*lineCost) {
	t.Helper()
	out := t.TempDir()
	bin, prof := filepath.Join(out, "bin"), filepath.Join(out, "mem.prof")
	build := exec.Command("go", append(append([]string{"build"}, flags...), "-o", bin, "./"+program)...)
	build.Dir = dir
	if text, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if text, err := exec.Command(bin, prof).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	data, err := os.ReadFile(prof)
	if err != nil {
		t.Fatal(err)
	}
	p, err := profile.Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	lines := map[sourceLine]*lineCost{}
	for _, s := range p.Sample {
		if len(s.Location) == 0 || len(s.Location[0].Line) == 0 {
			continue
		}
		leaf := s.Location[0].Line[0]
		if !strings.HasPrefix(leaf.Function.Name, "main.") {
			continue
		}
		k := sourceLine{filepath.Base(leaf.Function.Filename), int(leaf.Line)}
		if lines[k] == nil {
			lines[k] = &lineCost{}
		}
		lines[k].made += s.Value[1]
		if s.Value[3] != 0 {
			lines[k].live += s.Value[3]
			lines[k].liveSizes = append(lines[k].liveSizes, s.NumLabel["bytes"]...)
		}
	}
	return prof, lines
}

var idPosition = regexp.MustCompile(`([^/@]+\.go):([0-9]+):[0-9]+$`)

func lineAt(position string) sourceLine {
	m := idPosition.FindStringSubmatch(position)
	if m == nil {
		return sourceLine{}
	}
	n, _ := strconv.Atoi(m[2])
	return sourceLine{m[1], n}
}

func isLifetime(class string) bool {
	return slices.Contains([]string{coverage.ReclaimReusableStorage, coverage.ReclaimUniqueOwner, coverage.ReclaimTransferred,
		coverage.ReclaimBoundedBorrow, coverage.ReclaimRegion, coverage.ReclaimConditional}, class)
}

// creditedLines returns the bytes in a lifetime class by line, and the lines
// that hold a site with a lifetime.
func creditedLines(rc *coverage.Reclamation) (credited map[sourceLine]int64, claimed map[sourceLine]bool) {
	credited, claimed = map[sourceLine]int64{}, map[sourceLine]bool{}
	var total int64
	for _, s := range rc.Sites {
		if isLifetime(s.Primary) {
			claimed[lineAt(s.Position)] = true
			if s.Bytes > 0 {
				credited[lineAt(s.Position)] += s.Bytes
			}
			total += s.Bytes
		}
	}
	for _, l := range rc.AmbiguousLines {
		if isLifetime(l.Class) && len(l.Candidates) > 1 {
			credited[lineAt(l.Candidates[0])] += l.Bytes
			total += l.Bytes
		}
	}
	// Nothing in a lifetime class may escape this account.
	for _, c := range rc.Primary {
		if isLifetime(c.Class) {
			total -= c.Weight.Bytes
		}
	}
	if total != 0 {
		credited[sourceLine{"unaccounted", 0}] = total
	}
	return credited, claimed
}

// matrixProgram writes a program that puts each way to keep memory on the line
// of a buffer that dies, in each of several places for the two to stand.
func matrixProgram(t *testing.T, dir string) {
	t.Helper()
	routes := []struct{ expr, kept string }{
		{"&T{a: [61]int{n}}", "k"}, {"new(T)", "k"}, {"T{}", "&k"}, {"any(val)", "k"}, {"text+more", "k"}, {"string(bytes)", "k"},
		{"[]byte(text)", "k"}, {"[]int{n, 2, 3}", "k"}, {"make([]byte, n+9)", "k"}, {"make(chan int, 90)", "k"}, {"make(map[int]int, 90)", "k"},
		{"func() { tot += n }", "k"}, {"val.read", "k"}, {"map[int]int{n: n}", "k"}, {"append([]int(nil), ints...)", "k"},
		{"runtime.CallersFrames(nil)", "k"}, {"leak(T{})", "k"}, {"result()", "k"}, {"own.keep()", "k"}, {"leakAny(val)", "k"},
		{"lib.Leak(lib.Big{})", "k"}, {"fmt.Errorf(\"%d\", n+1000)", "k"}, {"reflect.New(reflect.TypeFor[T]())", "k"},
		{"struct{ x any }{val}", "k.x"}, {"val", "&k"}, {"n", "&k"}, {"ints[1]", "&k"}, {"*ptr", "&k"}, {"[2]T{}", "k[1:]"},
		{"strings.ToUpper(text)", "k"}, {"*new(T)", "&k"}, {"(*wraps).keep(&wraps{})", "k"},
		{"grown", "k"},
	}
	places := []string{
		"k, b := EXPR, make([]byte, n)\nKEEP\ntot += use(b)",
		"b, k := make([]byte, n), EXPR\nKEEP\ntot += use(b)",
		"k := EXPR; b := make([]byte, n)\nKEEP\ntot += use(b)",
		"b := make([]byte, n); k := EXPR; KEEP; tot += use(b)",
		"if k, b := (EXPR), make([]byte, n); use(b) > 0 {\nKEEP\n}",
		"for k, b, i := (EXPR), make([]byte, n), 0; i < 1; i++ {\nKEEP\ntot += use(b)\n}",
		"switch k, b := (EXPR), make([]byte, n); {\ndefault:\nKEEP\ntot += use(b)\n}",
		"k, b := EXPR,\nmake([]byte, n)\nKEEP\ntot += use(b)",
		"var k, b = EXPR, make([]byte, n)\nKEEP\ntot += use(b)",
		"func() {\nk, b := EXPR, make([]byte, n)\nKEEP\ntot += use(b)\n}()",
		"for range 2 {\nk, b := EXPR, make([]byte, n)\nKEEP\ntot += use(b)\n}",
		"for range one {\nk, b := EXPR, make([]byte, n)\nKEEP\ntot += use(b)\n}",
	}
	var src strings.Builder
	src.WriteString(`package main

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"

	"attack/lib"
)

type T struct{ a [61]int }
type wraps struct{ T }

var (
	tot   int
	kept  []any
	val   T
	ptr   = &val
	text  = "some text that does not fit a small buffer on the stack"
	more  = "and some more"
	bytes = []byte(text)
	ints  = []int{1, 2, 3}
	own   interface{ keep() int } = &wraps{}
)

//go:noinline
func use(p []byte) int { return len(p) }
//go:noinline
func (x T) read() { tot += x.a[0] }
func (x T) keep() int { kept = append(kept, &x); return 1 }
func leak(x T) int { kept = append(kept, &x); return 1 }
func result() (r T) { kept = append(kept, &r); return }
func leakAny[P any](x P) int { kept = append(kept, &x); return 1 }
func one(yield func() bool) { yield() }
`)
	var names []string
	for i, r := range routes {
		for j, p := range places {
			body := strings.NewReplacer("EXPR", r.expr, "KEEP", "kept = append(kept, "+r.kept+")").Replace(p)
			if r.expr == "grown" {
				body = "var grown []int\nfor i := range 24 {\ngrown = append(grown, i)\n}\n" + body
			}
			name := fmt.Sprintf("f%d_%d", i, j)
			fmt.Fprintf(&src, "\nfunc %s(n int) {\n%s\n}\n\nfunc g%s[P any](p P, n int) {\n%s\n}\n", name, body, name, body)
			names = append(names, name, "func(n int) { g"+name+"(1, n) }")
		}
	}
	src.WriteString("\nfunc main() {\nlib.Run([]func(int){\n" + strings.Join(names, ",\n") + ",\n})\n}\n")
	if err := os.Mkdir(filepath.Join(dir, "matrix"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "matrix", "main.go"), []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// reasons says why the bytes of a line were withheld.
func reasons(rc *coverage.Reclamation, l sourceLine) []string {
	for _, a := range rc.AmbiguousLines {
		if len(a.Candidates) > 0 && lineAt(a.Candidates[0]) == l {
			return a.Unaccounted
		}
	}
	return nil
}

// Programs that keep heap memory on the line of a buffer which dies. No byte
// of a line with retained memory may be in a lifetime class, and a line that
// holds nothing but its buffer must be credited in full.
//
// ALLOY_ATTACK=full adds a generated program with every combination of a way to
// keep memory and a place on the line, and repeats all of it with every
// dependency analysed and with other builds of the programs.
func TestReclamationNeverCreditsRetainedMemory(t *testing.T) {
	t.Parallel()
	dir := attackDir(t)
	type variant struct {
		scope  load.ScopeMode
		escape string
		flags  []string
	}
	variants := []variant{{load.ScopeApplication, "auto", nil}, {load.ScopeApplication, "", nil}}
	programs := []string{"traps", "panics", "redirect", "deferfunc", "deferlit", "defermethod", "deferiface"}
	if os.Getenv("ALLOY_ATTACK") == "full" {
		matrixProgram(t, dir)
		programs = append(programs, "matrix")
		variants = append(variants, variant{load.ScopeAll, "auto", nil}, variant{load.ScopeAll, "", nil})
		for _, f := range []string{"-gcflags=all=-l", "-gcflags=all=-N -l", "-gcflags=all=-l=4", "-race"} {
			// The messages would be about another build.
			variants = append(variants, variant{load.ScopeApplication, "", []string{f}})
		}
	}
	for _, program := range programs {
		traps, credit := marks(t, filepath.Join(dir, program), "trap"), marks(t, filepath.Join(dir, program), "credit")
		set := 0
		prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"./" + program}})
		if err != nil {
			t.Fatal(err)
		}
		profiles := map[string]string{}
		costs := map[string]map[sourceLine]*lineCost{}
		for _, v := range variants {
			name := fmt.Sprintf("%s %s escape=%q %v", program, v.scope, v.escape, v.flags)
			built := strings.Join(v.flags, " ")
			if profiles[built] == "" {
				profiles[built], costs[built] = runAttack(t, dir, program, v.flags...)
			}
			cost := costs[built]
			prog.Scope.Mode = v.scope
			rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true, EscapePath: v.escape, ProfilePath: profiles[built]})
			if err != nil {
				t.Fatal(err)
			}
			credited, claimed := creditedLines(rep.Reclamation)
			for l, n := range credited {
				if c := cost[l]; c == nil && strings.HasSuffix(l.file, ".go") {
					t.Errorf("%s: %v credited with %d bytes it did not make", name, l, n)
				} else if c != nil && c.live != 0 {
					t.Errorf("%s: %v credited with %d bytes, %d are retained in objects of %v bytes", name, l, n, c.live, c.liveSizes)
				}
			}
			retained, beside := 0, 0
			for l, c := range cost {
				if c.live != 0 {
					retained++
					if claimed[l] {
						beside++
					}
				}
			}
			set += beside
			for l := range traps {
				if len(v.flags) == 0 && (cost[l] == nil || cost[l].live == 0) {
					t.Errorf("%s: %v retains nothing, so it is no trap", name, l)
				}
			}
			for l := range credit {
				if cost[l] == nil || cost[l].live != 0 {
					t.Errorf("%s: %v is no plain line: %+v", name, l, cost[l])
				} else if v.escape == "auto" && credited[l] != cost[l].made {
					t.Errorf("%s: %v credited with %d of %d bytes: %v", name, l, credited[l], cost[l].made, reasons(rep.Reclamation, l))
				}
			}
			var sum int64
			for _, c := range rep.Reclamation.Primary {
				sum += c.Weight.Bytes
			}
			if sum != rep.Profile.AllocBytes || sum != rep.Reclamation.Baseline.Bytes {
				t.Errorf("%s: classes add to %d of %d bytes", name, sum, rep.Profile.AllocBytes)
			}
			t.Logf("%s: %d lines allocate, %d retain, %d of those beside a site with a lifetime; %d lines credited, %d bytes withheld", name, len(cost), retained, beside, len(credited), rep.Reclamation.LifetimeWithheld.Bytes)
		}
		if set == 0 {
			t.Errorf("%s: no retained memory is beside a site with a lifetime, so nothing was tested", program)
		}
		t.Logf("%s: %d traps", program, len(traps))
	}
}

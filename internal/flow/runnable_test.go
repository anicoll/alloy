package flow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/load"
)

func loadRunnable(t *testing.T, src string) *load.Program {
	t.Helper()
	dir := t.TempDir()
	for name, s := range map[string]string{"go.mod": "module example.com/m\n\ngo 1.24\n", "main.go": "package main\n" + src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

// Every way a function can come to run, with no static call to any of them.
func TestRunnable(t *testing.T) {
	prog := loadRunnable(t, `
import (
	"fmt"
	"sort"
)

type getter interface{ get() int }
type plain struct{}
func (plain) get() int { return 1 }
type gen[T any] struct{ v T }
func (gen[T]) get() int { return 2 }
func (*gen[T]) ptr() func() { return func() {} }
type embeds struct{ gen[string] }
type alias = gen[bool]
type nested struct{ m map[string][]*gen[float64] }
type inner[T any] struct{}
func (inner[T]) get() int { return 3 }
type outer[T any] struct{}
func (outer[T]) get() int { var g getter = inner[[]T]{}; return g.get() }
type never[T any] struct{}
func (never[T]) get() int { return 4 }
func unused[T any]() getter { type local struct{ gen[int8] }; return local{} }
type field struct{ f func() int }
var global = field{f: func() int { return 5 }}
var fromInit getter = gen[uint]{}
func init() { global.f() }
func bound() func() int { return gen[int16]{}.get }
func thunk() func(gen[int32]) int { return gen[int32].get }
type byLen []string
func (b byLen) Len() int { return len(b) }
func (b byLen) Less(i, j int) bool { return i < j }
func (b byLen) Swap(i, j int) {}
func asserted(x any) { _, _ = x.(gen[int64]) }
func deferred() { defer func() { recover() }() }
func main() {
	fmt.Println(plain{}, gen[int]{}, embeds{}, alias{}, nested{}, outer[int]{}, fromInit)
	sort.Sort(byLen(nil))
}
`)
	r := Runnable(prog)
	if r.Open != "" {
		t.Error(r.Open)
	}
	list := func(fns []*ssa.Function) []string {
		var out []string
		for _, fn := range fns {
			out = append(out, strings.ReplaceAll(fn.String(), "example.com/m.", ""))
		}
		return out
	}
	got := list(r.Functions)
	for _, want := range []string{
		"(plain).get", "init", "init#1", "init$1", "(byLen).Swap", "deferred$1",
		"(gen[int]).get", "(gen[string]).get", "(gen[bool]).get", "(gen[float64]).get", "(gen[uint]).get", "(gen[int8]).get",
		"(gen[int16]).get", "(gen[int32]).get", "(gen[int64]).get", "(*gen[int]).ptr", "(*gen[int]).ptr$1",
		"(outer[int]).get", "(inner[[]int]).get",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("%s is not listed", want)
		}
	}
	generic := list(r.Generic)
	slices.Sort(generic)
	if want := []string{"(never[T]).get", "unused"}; !slices.Equal(generic, want) {
		t.Errorf("generic functions without an instance: %q, want %q", generic, want)
	}
	// What go/ssa needs for this program is a subset.
	listed := map[*ssa.Function]bool{}
	for _, fn := range slices.Concat(r.Functions, r.Generic) {
		listed[fn] = true
	}
	for fn := range ssautil.AllFunctions(prog.SSA) {
		if declaringPkg(fn) == "example.com/m" && fn.Blocks != nil && !listed[fn] && (fn.TypeParams() == nil || fn.Origin() != nil) {
			t.Errorf("%s (%s) is needed by the program and not listed", fn, fn.Synthetic)
		}
	}
	// The graph over them has each one, so a trace can enter it.
	g := BuildDeclared(prog)
	for _, fn := range r.Functions {
		if !g.member[fn] {
			t.Errorf("%s is not in the graph", fn)
		}
	}
}

// A function past MaxFunctions is not a function without effects.
func TestFunctionLimitIsAFact(t *testing.T) {
	prog := loadRunnable(t, `
var sink []byte
type t struct{}
func (t) keep(b []byte) { sink = b }
func (t) get() []byte { return id(make([]byte, 3)) }
func id(b []byte) []byte { return b }
func f() { b := make([]byte, 3); t{}.keep(b) }
func g() { b := make([]byte, 3); func() { go func() { sink = b }() }() }
func h() { b := make([]byte, 3); b = id(b) }
func main() { f(); g(); h(); sink = t{}.get() }
`)
	prog.Scope.MaxFunctions = 1 // the members of the package are always in
	graph := Build(prog)
	for fn, want := range map[string]string{"f": "unmodelled_callee", "g": "unmodelled_callee", "h": "analysis_limit_exceeded"} {
		found := false
		for _, s := range graph.AllocSites() {
			if s.Function.Name() == fn && s.Kind == "make_slice" || s.Kind == "alloc" && s.Function.Name() == fn {
				found = true
				if tr := graph.TraceFrom(s, map[ssa.Value][]string{s.Value: nil}, DeepMode); !tr.HasBlockerCode(want) {
					t.Errorf("%s: want %s, got %v", s.ID, want, tr.Blockers)
				}
			}
		}
		if !found {
			t.Errorf("%s allocates nothing", fn)
		}
	}
}

// The methods that only BuildDeclared has bring calls with them. Such a call
// must not make a function look as if it had no other callers.
func TestDeclaredCallersAreNotAllCallers(t *testing.T) {
	prog := loadRunnable(t, `
type maker interface{ make() []byte }
type t struct{ n int }
func (t) make() []byte { return make([]byte, 1) }
func (x t) hidden() int {
	in := func() []byte { return make([]byte, 5) }
	out := func() []byte { return make([]byte, 6) }
	f = out
	return len(x.make()) + len(value()) + len(Exported()) + len(both()) + len(spawned()) + len(in()) + len(out())
}
func value() []byte { return make([]byte, 2) }
func Exported() []byte { return make([]byte, 3) }
func both() []byte { return make([]byte, 4) }
func spawned() []byte { return make([]byte, 7) }
func unused[P any](p P) func() []byte { g := value; return g }
var f func() []byte
var m maker = t{}
func main() { _ = len(both()); go spawned(); m.make() }
`)
	unknown := func(g *Graph) map[string]bool {
		out := map[string]bool{}
		for _, s := range g.AllocSites() {
			tr := g.TraceFrom(s, map[ssa.Value][]string{s.Value: nil}, DeepMode)
			if fn := s.Function.Name(); strings.Contains(s.Object, "byte") {
				out[fn] = tr.HasBlockerCode("returned_to_unknown_caller")
			}
		}
		return out
	}
	before, after := unknown(Build(prog)), unknown(BuildDeclared(prog))
	if _, ok := before["make"]; ok {
		t.Error("Build lists the method, so this test shows nothing")
	}
	for fn, want := range map[string]bool{"make": true, "value": true, "Exported": true, "spawned": true, "both": false, "hidden$1": false, "hidden$2": true} {
		if got, ok := after[fn]; !ok || got != want {
			t.Errorf("%s: unknown caller = %v (listed %v), want %v", fn, got, ok, want)
		}
	}
	for fn, was := range before {
		if was && !after[fn] {
			t.Errorf("%s: the larger graph lost the unknown caller", fn)
		}
	}
}

func TestDeclaredCallersAreNotAllChannels(t *testing.T) {
	prog := loadRunnable(t, `
type t struct{}
func (t) hidden() { ch := make(chan []byte); go Send(ch); <-ch }
func Send(ch chan []byte) { ch <- make([]byte, 1) }
func known() { ch := make(chan []byte); go Direct(ch); <-ch }
func Direct(ch chan []byte) { ch <- make([]byte, 1) }
func main() { known() }
`)
	g := BuildDeclared(prog)
	for fn, want := range map[string]int{"Send": 2, "Direct": 1} {
		p := prog.Roots[0].Func(fn).Params[0]
		if got := g.ChannelRoots(p); len(got) != want {
			t.Errorf("%s: %d channel roots, want %d: %v", fn, len(got), want, got)
		}
	}
}

// Dependencies are loaded with their bodies for some scopes. That does not put
// them in scope.
func TestDeclaredKeepsToTheScope(t *testing.T) {
	prog := loadRunnable(t, `
import "strings"
type t struct{}
func (t) hidden() string { return strings.ToUpper("x") }
func main() {}
`)
	prog, err := load.Load(load.Options{Dir: prog.Options.Dir, Dependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	g := BuildDeclared(prog)
	if !slices.ContainsFunc(Runnable(prog).Functions, func(fn *ssa.Function) bool { return pkgOf(fn) != "example.com/m" }) {
		t.Error("Runnable lists no dependency, so this test shows nothing")
	}
	for _, fn := range g.Functions {
		if pkgOf(fn) != "example.com/m" {
			t.Errorf("%s is in the graph", fn)
		}
	}
}

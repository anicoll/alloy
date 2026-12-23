package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/testexec"
)

var (
	growthFlag  = []string{"-growth"}
	typedFlags  = []string{"-typed", "-trust-decoders"}
	regionsFlag = []string{"-regions"}
)

// loopDeclines are programs that keep a loop's storage past the iteration.
// reason is what the report must name at the allocation, fact a blocker that
// the decision record must hold. Under regions the member of a cohort that ends
// with its iteration may still get a buffer of its own.
//
// Most of them the strategy's own checks decline as well. Only the shared
// decision declines *_shared_helper, whose buffers are not kept, *_generic_iface,
// *_generic_typefor, typed_self_reference and typed_child_parent: at least one
// per strategy, so that a strategy that stops asking fails here.
var loopDeclines = []struct {
	strategy, fixture, pattern string
	flags                      []string
	reason, fact               string
}{
	{"bytes", "bytes_deep_chain", ".", nil, "callee_retains", "store_escape"},
	{"bytes", "bytes_map_key", ".", nil, "callee_retains", "store_to_map"},
	{"bytes", "bytes_dup_arg", ".", nil, "callee_retains", "store_escape"},
	{"bytes", "bytes_returned_alias", ".", nil, "alias_stored", "store_escape"},
	{"bytes", "bytes_method_receiver", ".", nil, "unmodelled_use", "store_escape"},
	{"bytes", "bytes_generic_retains", ".", nil, "alias_stored", "store_escape"},
	{"bytes", "bytes_generic_iface", ".", nil, "instantiation_not_analysed", "instantiation_not_analysed"},
	{"bytes", "bytes_generic_lib", "./lib", nil, "callers_not_analysed", "callers_not_analysed"},
	{"bytes", "bytes_generic_lib", "./...", nil, "alias_stored", "store_escape"},
	{"bytes", "bytes_generic_typefor", ".", nil, "instantiation_not_analysed", "instantiation_not_analysed"},
	{"bytes", "bytes_generic_dependency", ".", nil, "instantiation_not_analysed", "instantiation_not_analysed"},
	{"bytes", "bytes_shared_helper", ".", nil, "store_escape", "store_escape"},
	{"bytes", "bytes_pointer_integer", ".", nil, "callee_retains", "reference_to_integer"},
	{"bytes", "bytes_reinterpreted", ".", nil, "callee_retains", "unsafe_conversion"},
	{"bytes", "bytes_cond_dest", ".", nil, "callee_retains", "store_escape"},
	{"bytes", "bytes_held_address", ".", nil, "back_edge_alias", "back_edge_alias"},
	{"growth", "growth_held_address", ".", growthFlag, "callee pickLocalCarried may retain", "result_escapes"},
	{"growth", "growth_cond_dest", ".", growthFlag, "callee keep may retain", "store_escape"},
	{"growth", "growth_deep_chain", ".", growthFlag, "callee a may retain", "store_escape"},
	{"growth", "growth_map_key", ".", growthFlag, "callee note may retain", "store_to_map"},
	{"growth", "growth_returned", ".", growthFlag, "callee same may retain", "store_escape"},
	{"growth", "growth_old_subslice", ".", growthFlag, "reslice up to a bound", "previous_generation_retained"},
	{"growth", "growth_generic_iface", ".", growthFlag, "instantiation_not_analysed", "instantiation_not_analysed"},
	{"growth", "growth_pointer_integer", ".", growthFlag, "callee second may retain", "reference_to_integer"},
	{"typed", "typed_deep_chain", ".", typedFlags, "callee_retains", "store_escape"},
	{"typed", "typed_map_key", ".", typedFlags, "callee_retains", "store_to_map"},
	{"typed", "typed_interior_pointer", ".", typedFlags, "callee_retains", "store_escape"},
	{"typed", "typed_kept_field", ".", typedFlags, "retained_across_unproven_call", "store_escape"},
	{"typed", "typed_generic_retains", ".", typedFlags, "unmodelled_use", "store_escape"},
	{"typed", "typed_generic_iface", ".", typedFlags, "instantiation_not_analysed", "instantiation_not_analysed"},
	{"typed", "typed_self_reference", ".", typedFlags, "stored_in_followed_memory", "stored_in_followed_memory"},
	{"typed", "typed_child_parent", ".", typedFlags, "stored_in_followed_memory", "stored_in_followed_memory"},
	{"typed", "typed_cond_dest", ".", typedFlags, "callee_retains", "store_escape"},
	{"typed", "typed_held_address", ".", typedFlags, "back_edge_alias", "back_edge_alias"},
	{"typed", "typed_cond_owner", ".", typedFlags, "callee_retains", "store_escape"},
	{"typed", "typed_iface_field", ".", typedFlags, "callee_retains", "interface_box"},
	{"typed", "typed_linked_list", ".", typedFlags, "callee_retains", "store_escape"},
	{"typed", "typed_elem_pointer", ".", typedFlags, "callee_retains", "store_escape"},
	{"typed", "typed_append_record", ".", typedFlags, "callee_retains", "store_escape"},
	{"typed", "typed_pointer_integer", ".", typedFlags, "callee_retains", "reference_to_integer"},
	{"regions", "regions_deep_chain", ".", regionsFlag, "callee_retains", "store_escape"},
	{"regions", "regions_map_key", ".", regionsFlag, "callee_retains", "store_to_map"},
	{"regions", "regions_cond_dest", ".", regionsFlag, "callee_retains", "store_escape"},
	{"regions", "regions_held_address", ".", regionsFlag, "back_edge_alias", "back_edge_alias"},
	{"regions", "regions_captured", ".", regionsFlag, "closure_capture", "captured"},
	{"regions", "regions_generic_iface", ".", regionsFlag, "instantiation_not_analysed", "instantiation_not_analysed"},
	{"regions", "regions_pointer_integer", ".", regionsFlag, "callee_retains", "reference_to_integer"},
	{"regions", "regions_shared_helper", ".", regionsFlag, "store_escape", "store_escape"},
	{"regions", "regions_generic_typefor", ".", regionsFlag, "instantiation_not_analysed", "instantiation_not_analysed"},
}

// loopControls are programs in which every use ends with the iteration. want is
// the number of rewritten sites.
var loopControls = []struct {
	fixture string
	flags   []string
	want    int
}{
	{"bytes_control", nil, 3},
	{"bytes_same_line", nil, 1},
	{"bytes_local_pointer", nil, 1},
	{"bytes_held_address_control", nil, 6},
	{"bytes_shadowed_length", nil, 1},
	{"bytes_length_type", nil, 6},
	{"growth_control", growthFlag, 1},
	{"typed_control", typedFlags, 3},
	{"typed_loaded", typedFlags, 4},
	{"typed_held_address_control", typedFlags, 6},
	{"typed_length_type", typedFlags, 3},
	{"regions_control", regionsFlag, 3},
	{"regions_held_address_control", regionsFlag, 12},
	{"regions_length_type", regionsFlag, 2},
}

// loopReuse runs golife reuse over a fixture and returns its report, the
// decision records and the overlay ("" when nothing was rewritten).
func loopReuse(t *testing.T, bin, dir, pattern string, flags []string) (string, []ownership.Record, string) {
	t.Helper()
	out := t.TempDir()
	args := slices.Concat([]string{"reuse", "-stack-filter=false", "-dir", dir, "-out", out, "-decisions", filepath.Join(out, "decisions")}, flags, []string{pattern})
	rep, err := testexec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("golife reuse: %v\n%s", err, rep)
	}
	f, err := os.Open(filepath.Join(out, "decisions"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var recs []ownership.Record
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var r ownership.Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	overlay := filepath.Join(out, "overlay.json")
	if _, err := os.Stat(overlay); err != nil {
		overlay = ""
	}
	return string(rep), recs, overlay
}

// Issue #171: storage that a program can still reach after the iteration is not
// reused, and the report and the decision record say why.
func TestLoopReuseOwnershipDeclines(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	for _, tc := range loopDeclines {
		t.Run(tc.strategy+"/"+tc.fixture+strings.TrimPrefix(tc.pattern, "."), func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			rep, recs, overlay := loopReuse(t, bin, dir, tc.pattern, tc.flags)
			rewritten, strategies := "TRANSFORMED", []string{tc.strategy}
			if tc.strategy == ownership.Regions {
				rewritten = "per-iteration slab"
				strategies = append(strategies, ownership.Bytes) // a member outside the cohort
			}
			if strings.Contains(rep, rewritten) || !strings.Contains(rep, tc.reason) {
				t.Errorf("want a decline naming %s:\n%s", tc.reason, rep)
			}
			if !slices.ContainsFunc(recs, func(r ownership.Record) bool {
				return slices.Contains(strategies, r.Strategy) && r.Decision == "decline" && r.EmittedDiff == "" &&
					slices.ContainsFunc(r.Blockers, func(b ownership.Blocker) bool { return b.Name == tc.fact })
			}) {
				t.Errorf("no %s record declines with %s: %+v", tc.strategy, tc.fact, recs)
			}
			if overlay == "" {
				return
			}
			stock, err := goCmd(t, dir, "run", ".")
			if err != nil {
				t.Fatalf("stock: %v\n%s", err, stock)
			}
			if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
				t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
			}
		})
	}
}

// The controls are rewritten and still print what stock prints.
func TestLoopReuseOwnershipControls(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	for _, tc := range loopControls {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			rep, _, overlay := loopReuse(t, bin, dir, ".", tc.flags)
			if n := strings.Count(rep, "TRANSFORMED"); n != tc.want || overlay == "" {
				t.Fatalf("%d sites rewritten, want %d:\n%s", n, tc.want, rep)
			}
			stock, err := goCmd(t, dir, "run", ".")
			if err != nil {
				t.Fatalf("stock: %v\n%s", err, stock)
			}
			if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
				t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
			}
		})
	}
}

// The overlay may be used with go test. A test file that instantiates a loop
// with other type arguments runs the rewritten source as well.
func TestLoopReuseCountsTestInstantiations(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir := fixtureDir("ownership171", "bytes_generic_test")
	rep, _, overlay := loopReuse(t, bin, dir, ".", nil)
	if overlay != "" {
		if out, err := goCmd(t, dir, "test", "-count=1", "-overlay="+overlay, "."); err != nil {
			t.Errorf("the rewrite breaks a passing test: %v\n%s", err, out)
		}
	}
	if strings.Contains(rep, "TRANSFORMED") || !strings.Contains(rep, "test_files_not_analysed") {
		t.Errorf("want a decline that names the test files:\n%s", rep)
	}
}

// testFileChanges are programs whose own output a rewrite keeps, but in whose
// test build a call of a loop goes to a function of the test file, which keeps
// the storage. blocker is the reason that report and record name.
var testFileChanges = []struct {
	strategy, fixture string
	flags             []string
}{
	{"bytes", "bytes_test_override", nil},
	{"bytes", "bytes_test_override_deep", nil},
	{"bytes", "bytes_test_override_dep", nil},
	{"bytes", "bytes_test_override_typearg", nil},
	{"bytes", "bytes_test_builtin", nil},
	{"growth", "growth_test_override", growthFlag},
	{"typed", "typed_test_override", typedFlags},
	{"typed", "typed_test_decoder", typedFlags},
	{"regions", "regions_test_override", regionsFlag},
}

// go test compiles in-package test files into the package, also for the packages
// that import it. A method there can hide a promoted one, and a function a builtin,
// so that code outside the test files calls something else.
func TestLoopReuseCountsCalleesOfTheTestBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	for _, tc := range testFileChanges {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			rep, recs, overlay := loopReuse(t, bin, dir, "./...", tc.flags)
			if out, err := goCmd(t, dir, "test", "-count=1", "./..."); err != nil {
				t.Fatalf("stock test: %v\n%s", err, out)
			}
			if overlay != "" {
				if out, err := goCmd(t, dir, "test", "-count=1", "-overlay="+overlay, "./..."); err != nil {
					t.Errorf("the rewrite breaks a passing test: %v\n%s", err, out)
				}
			}
			const blocker = "test_files_change_callee"
			if strings.Contains(rep, "TRANSFORMED") || !strings.Contains(rep, blocker) {
				t.Errorf("want a decline naming %s:\n%s", blocker, rep)
			}
			if !slices.ContainsFunc(recs, func(r ownership.Record) bool {
				return r.Strategy == tc.strategy && r.Decision == "decline" &&
					slices.ContainsFunc(r.Blockers, func(b ownership.Blocker) bool { return b.Name == blocker })
			}) {
				t.Errorf("no %s record declines with %s", tc.strategy, blocker)
			}
		})
	}
	// Test files that change no callee cost nothing.
	for strategy, flags := range map[string][]string{"bytes": nil, "growth": growthFlag, "typed": typedFlags, "regions": regionsFlag} {
		t.Run("test_files_control/"+strategy, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", "test_files_control")
			rep, recs, overlay := loopReuse(t, bin, dir, "./...", flags)
			if overlay == "" || !slices.ContainsFunc(recs, func(r ownership.Record) bool { return r.Strategy == strategy && r.EmittedDiff != "" }) {
				t.Fatalf("no %s rewrite:\n%s", strategy, rep)
			}
			stock, err := goCmd(t, dir, "run", ".")
			if err != nil {
				t.Fatalf("stock: %v\n%s", err, stock)
			}
			if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
				t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
			}
			if out, err := goCmd(t, dir, "test", "-count=1", "-overlay="+overlay, "./..."); err != nil {
				t.Errorf("the rewrite breaks a passing test: %v\n%s", err, out)
			}
		})
	}
}

// The overlay may be used with any program of the module. One that was not loaded
// can run a generic loop of a library with other type arguments.
func TestLoopReuseCountsOtherPrograms(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir := fixtureDir("ownership171", "bytes_second_main")
	out := t.TempDir()
	rep, err := testexec.Command(bin, "reuse", "-stack-filter=false", "-dir", dir, "-out", out, "./cmd/a", "./lib").CombinedOutput()
	if err != nil {
		t.Fatalf("golife reuse: %v\n%s", err, rep)
	}
	overlay := filepath.Join(out, "overlay.json")
	if _, err := os.Stat(overlay); err == nil {
		stock, _ := goCmd(t, dir, "run", "./cmd/b")
		if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "./cmd/b"); err != nil || got != stock {
			t.Errorf("command b prints %q (%v), stock %q", got, err, stock)
		}
	}
	if s := string(rep); strings.Contains(s, "TRANSFORMED") || !strings.Contains(s, "callers_not_analysed") || !strings.Contains(s, "cmd/b") {
		t.Errorf("want a decline that names the other program:\n%s", s)
	}
}

// Reports of programs that must not be rewritten for a reason of the backend,
// not of the shared decision, and must still print what stock prints.
func TestLoopReuseBackendDeclines(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	for _, tc := range []struct {
		fixture string
		flags   []string
		reason  string
		times   int
	}{
		{"bytes_line_directive", nil, "line_directive", 2},
		{"bytes_line_other_file", nil, "line_directive", 2},
		{"typed_line_directive", typedFlags, "line_directive", 2},
		{"typed_generic_element", typedFlags, "generic_element_size", 2},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			rep, _, overlay := loopReuse(t, bin, dir, ".", tc.flags)
			if strings.Contains(rep, "TRANSFORMED") || strings.Count(rep, tc.reason+":") != tc.times {
				t.Errorf("want %d declines naming %s:\n%s", tc.times, tc.reason, rep)
			}
			if overlay == "" {
				return
			}
			stock, _ := goCmd(t, dir, "run", ".")
			if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
				t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
			}
		})
	}
}

// A form that the typed rewrite cannot spell, or not in the file's language
// version, declines by itself. The other allocations are still rewritten.
func TestTypedReuseDeclinesUnsupportedForms(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	for _, tc := range []struct{ fixture, reason string }{
		{"typed_new_value", "new_of_value:"},
		{"typed_no_clear", "go_version_without_clear:"},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixtureDir("ownership171", tc.fixture)
			rep, _, overlay := loopReuse(t, bin, dir, ".", typedFlags)
			if strings.Count(rep, "TRANSFORMED") != 1 || strings.Count(rep, tc.reason) != 1 || overlay == "" {
				t.Fatalf("want one rewrite and one decline naming %s:\n%s", tc.reason, rep)
			}
			stock, _ := goCmd(t, dir, "run", ".")
			if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
				t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
			}
		})
	}
}

// On a system where a backslash is a character like any other, a\b.go and a/b.go
// are two files. A plan for one must not rewrite the other.
func TestLoopReuseTellsBackslashNamesApart(t *testing.T) {
	if testing.Short() || filepath.Separator == '\\' {
		t.Skip("builds and runs programs whose file names Windows does not allow")
	}
	const loop = `(in []string) (out [][]byte) {
	for _, s := range in {
		b := make([]byte, len(s)+2)
		copy(b, s)
		out = append(out, %s)
	}
	return out
}
`
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("a/b.go", "package a\n\nfunc Loop"+strings.Replace(loop, "%s", "[]byte(string(b))", 1))
	write(`a\b.go`, "package main\n\nfunc loop"+strings.Replace(loop, "%s", "b", 1)) // the same position
	write("main.go", `package main

import (
	"fmt"

	"example.com/m/a"
)

func main() { fmt.Printf("%q %q\n", a.Loop([]string{"x", "y"}), loop([]string{"x", "y"})) }
`)
	rep, _, overlay := loopReuse(t, buildGolife(t), dir, "./...", nil)
	if strings.Count(rep, "TRANSFORMED") != 1 || overlay == "" {
		t.Fatalf("want a rewrite of a/b.go alone:\n%s", rep)
	}
	stock, _ := goCmd(t, dir, "run", ".")
	if got, err := goCmd(t, dir, "run", "-overlay="+overlay, "."); err != nil || got != stock {
		t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
	}
}

// The module may lie anywhere. In a glob pattern the directory name here would
// stand for others, and the test file that instantiates the loop be missed.
func TestLoopReuseFindsTestFilesInAnyDirectory(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	for _, name := range []string{"br[ack]", "a b=c@d", "\u00fcml\u00e4ut", "x*?"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), name)
			if err := os.CopyFS(dir, os.DirFS(fixtureDir("ownership171", "bytes_generic_test"))); err != nil {
				t.Skip(err)
			}
			rep, _, overlay := loopReuse(t, bin, dir, ".", nil)
			if overlay != "" || !strings.Contains(rep, "test_files_not_analysed") {
				t.Errorf("want a decline that names the test files:\n%s", rep)
			}
		})
	}
}

// Types that lead back to themselves through elements, values, results and type
// arguments, in loops that every strategy looks at. The analyses must end.
func TestLoopReuseOfRecursiveTypes(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": `package main

type L []L
type Tree map[string]Tree
type P *P
type C chan C
type F func(F) F
type I interface{ M(I) I }
type A [2][]A
type N[T any] struct { v T; kids []N[T]; m map[string]N[T] }
type X[T any] struct{ b []Y[T] }
type Y[T any] struct{ a map[string]X[T] }
type Z[T any] []Z[T]
type E struct { l L; t Tree; a A; n N[int]; z Z[string]; x X[Tree] }

func use[T any](x []T) int { return len(x) }

func gen[T any](n int) int {
	type loc []loc
	type rec struct { k []rec; t T }
	s := 0
	for i := range n {
		a, b, c := make([]loc, i+1), make([]rec, i+1), make([]N[T], i+1)
		r := &rec{t: c[0].v}
		s += len(a) + len(b) + len(c) + len(r.k)
	}
	return s
}

func main() {
	n := 0
	for i := range 3 {
		a, b, c, d := make([]L, i+1), make([]Tree, i+1), make([]P, i+1), make([]C, i+1)
		e, f, g, h := make([]F, i+1), make([]I, i+1), make([]A, i+1), make([]N[int], i+1)
		j, k := make([]Z[int], i+1), make([]X[int], i+1)
		l, m := &E{}, &N[L]{}
		a[0], b[0] = L{}, Tree{"a": nil}
		n += use(a) + use(b) + use(c) + use(d) + use(e) + use(f) + use(g) + use(h) + use(j) + use(k) + len(l.l) + len(m.kids) + len(b[0])
	}
	println(n, gen[int](3), gen[L](2))
}
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := buildGolife(t)
	rep, _, overlay := loopReuse(t, bin, dir, ".", []string{"-growth", "-typed", "-regions"})
	if overlay == "" {
		t.Fatalf("nothing was rewritten:\n%s", rep)
	}
	if got, want := buildAndRun(t, dir, overlay), buildAndRun(t, dir, ""); got != want {
		t.Errorf("output changed: %q, want %q", got, want)
	}
}

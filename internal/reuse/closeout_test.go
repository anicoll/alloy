package reuse

import (
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/slotgen"
)

// Regression coverage from the #92 closeout. Fixtures live in
// testdata/closeout (see its README for the finding each one pins) and in
// docs/audit/closeout/testdata (the audit reproducers). Every case asserts
// the CORRECT current behaviour: the rewritten program prints what the
// original prints, and each site is rewritten or declined as stated.

const closeoutDocs = "../../docs/audit/closeout/testdata"

// passes selects which transformation passes a configuration enables.
type passes struct{ typed, growth, slots, regions bool }

func (p passes) options(prog *load.Program) Options {
	set := reclaim.Build(prog, "test")
	opts := Options{MaxRetain: 1 << 20, Plans: set}
	if p.typed {
		opts.Typed = set
	}
	if p.growth {
		opts.Growth, opts.Appends = true, appendgen.Analyse(prog, "test")
	}
	if p.slots {
		opts.Slots = slotgen.Analyse(prog, "test")
		opts.Slots.Switch = &slotgen.Switch{State: slotgen.StateUnsafe} // slot reuse is off without it
	}
	if p.regions {
		opts.Regions = region.Analyse(prog, "test")
	}
	return opts
}

var closeoutConfigs = []struct {
	name string
	p    passes
}{
	{"plan", passes{}},
	{"typed", passes{typed: true}},
	{"growth", passes{growth: true}},
	{"slots", passes{slots: true}},
	{"regions", passes{regions: true}},
	{"typed+growth", passes{typed: true, growth: true}},
	{"typed+slots", passes{typed: true, slots: true}},
	{"typed+regions", passes{typed: true, regions: true}},
	{"all", passes{true, true, true, true}},
}

func transformDir(t *testing.T, dir string, opts func(*load.Program) Options) *Result {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(prog.Packages, opts(prog))
	if err != nil {
		t.Fatalf("transform: %v", err)
	}
	return res
}

func sameOutput(t *testing.T, dir string, res *Result) {
	t.Helper()
	want := runProgram(t, dir, "")
	got := want
	if len(res.Files) > 0 {
		got = runProgram(t, dir, overlayFor(t, res))
	}
	if got != want {
		t.Fatalf("rewrite changed behaviour\nwant %q\n got %q\nsites %+v", want, got, res.Sites)
	}
}

// kinds counts the transformed sites by Kind ("" is the byte pass).
func kinds(res *Result) map[string]int {
	m := map[string]int{}
	for _, s := range res.Sites {
		if s.Transformed {
			m[s.Kind]++
		}
	}
	return m
}

// TestCloseoutComposedPasses covers composition (typed with growth, slots and
// regions, and every pass at once), multi-file packages, generics and
// loop-local types for every pass. The kitchen programs hold one site of each
// kind; each configuration must rewrite exactly the kinds it enables, and the
// output must not change.
func TestCloseoutComposedPasses(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	// kitchen: single file. kitchen_multifile: the same program split over
	// five files. kitchen_generic: generic functions and a generic type.
	// kitchen_localtype: the typed allocations use a type declared in the
	// loop body (TR-004).
	for _, fx := range []string{"kitchen", "kitchen_multifile", "kitchen_generic", "kitchen_localtype"} {
		for _, cfg := range closeoutConfigs {
			t.Run(fx+"/"+cfg.name, func(t *testing.T) {
				dir := copyTree(t, filepath.Join("testdata", "closeout", fx))
				res := transformDir(t, dir, cfg.p.options)
				got := kinds(res)
				want := map[string]int{"": 2}
				if cfg.p.growth {
					want["growth"] = 1
				}
				if cfg.p.slots {
					want["slot"] = 1
				}
				if cfg.p.typed && fx != "kitchen_localtype" {
					want["typed_record"], want["typed_slice"] = 1, 1
				}
				for k, n := range want {
					if got[k] != n {
						t.Errorf("kind %q: %d sites transformed, want %d (all: %v)\nsites %+v", k, got[k], n, got, res.Sites)
					}
				}
				for k, n := range got {
					if want[k] == 0 {
						t.Errorf("kind %q transformed (%d) but the configuration does not enable it", k, n)
					}
				}
				if cfg.p.regions {
					for _, s := range res.Sites {
						if s.Transformed && s.Kind == "" && s.Region == "" {
							t.Errorf("byte site %s is not in the region cohort: %+v", s.Var, s)
						}
					}
				}
				if fx == "kitchen_localtype" && cfg.p.typed {
					declined := 0
					for _, s := range res.Sites {
						if strings.Contains(s.Reason, "local_type_declared_in_loop") {
							declined++
						}
					}
					if declined != 3 { // &Loc{}, new(Loc), make([]Loc, n)
						t.Errorf("%d typed sites declined local_type_declared_in_loop, want 3: %+v", declined, res.Sites)
					}
				}
				sameOutput(t, dir, res)
			})
		}
	}
}

// TestCloseoutShadowedPredeclared: a package that redeclares a predeclared
// identifier the generated text uses declines every rewrite of that package
// (positive rule: the generated identifiers must all be the builtins); one
// that redeclares a name the generated text does not use is rewritten as
// usual. Either way the output is unchanged.
func TestCloseoutShadowedPredeclared(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	// The generated text of the all-passes rewrite of the kitchen program
	// uses make, nil, cap, clear and len; copy and new never appear in it.
	used := map[string]bool{"len": true, "nil": true, "clear": true, "make": true, "cap": true, "copy": false, "new": false}
	for _, name := range []string{"len", "copy", "nil", "clear", "new", "make", "cap"} {
		t.Run(name, func(t *testing.T) {
			dir := copyTree(t, filepath.Join("testdata", "closeout", "kitchen"))
			src, err := os.ReadFile(filepath.Join(dir, "main.go"))
			if err != nil {
				t.Fatal(err)
			}
			// A local variable is a redeclaration the package-wide scan sees.
			probe := "\nfunc shadowProbe() int {\n\t" + name + " := 1\n\treturn " + name + "\n}\n"
			if err := os.WriteFile(filepath.Join(dir, "main.go"), append(src, probe...), 0o644); err != nil {
				t.Fatal(err)
			}
			res := transformDir(t, dir, passes{true, true, true, true}.options)
			n := 0
			for _, s := range res.Sites {
				if s.Transformed {
					n++
				}
			}
			if used[name] {
				found := false
				for _, s := range res.Sites {
					found = found || strings.Contains(s.Reason, "predeclared identifier "+name)
				}
				if n != 0 || !found {
					t.Errorf("%d sites rewritten, want none declined for shadowing %s: %+v", n, name, res.Sites)
				}
			} else if n == 0 {
				t.Errorf("%s does not appear in generated text, yet nothing was rewritten: %+v", name, res.Sites)
			}
			sameOutput(t, dir, res)
		})
	}
}

// TR-004 (contained): the typed pass allows only types declared at package
// level or in a scope enclosing the loop. The audit's Loc is declared in the
// loop body, so the site declines; before the containment the rewrite named
// Loc outside the loop and the program did not build.
func TestTypedDeclinesLoopLocalType(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	dir := copyTree(t, filepath.Join(closeoutDocs, "TR-004"))
	res := transformDir(t, dir, passes{typed: true}.options)
	if len(res.Sites) == 0 {
		t.Fatal("no sites found")
	}
	for _, s := range res.Sites {
		if s.Transformed || !strings.Contains(s.Reason, "local_type_declared_in_loop") {
			t.Errorf("site must decline with local_type_declared_in_loop: %+v", s)
		}
	}
	sameOutput(t, dir, res)
}

// A type declared before the loop, in the enclosing function, is in scope at
// the hoist point and stays eligible (the positive side of the same rule).
func TestTypedAllowsTypeInEnclosingScope(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	dir := writeModule(t, `package main

import "fmt"

var sink int

//go:noinline
func use(n *int, s string) { sink += *n + len(s) }

func f(msgs []string) {
	type Enclosing struct {
		N    int
		Name string
	}
	for _, m := range msgs {
		r := &Enclosing{}
		r.N, r.Name = len(m), m
		use(&r.N, r.Name)
	}
}

func main() { f([]string{"a", "bb", "ccc"}); fmt.Println(sink) }
`)
	res := transformDir(t, dir, passes{typed: true}.options)
	if kinds(res)["typed_record"] != 1 {
		t.Fatalf("a type declared before the loop must stay eligible: %+v", res.Sites)
	}
	sameOutput(t, dir, res)
}

// RT-003 (contained): with a compiler stack-allocation filter, no pass
// turns a constant-size allocation the stock compiler keeps off the heap
// into a retained heap buffer.
func TestStackAllocatedFilterAppliesToEveryPass(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	stack := func(from, to token.Position) bool { return true }
	for _, cfg := range []string{"plan", "typed", "growth+slots", "regions"} {
		t.Run(cfg, func(t *testing.T) {
			dir := copyTree(t, filepath.Join(closeoutDocs, "RT-003"))
			opts := func(prog *load.Program) Options {
				var o Options
				switch cfg {
				case "typed":
					o = passes{typed: true}.options(prog)
				case "growth+slots":
					o = passes{growth: true, slots: true}.options(prog)
				case "regions":
					o = passes{regions: true}.options(prog)
				default:
					o = passes{}.options(prog)
				}
				o.StackAllocated = stack
				return o
			}
			res := transformDir(t, dir, opts)
			if len(res.Sites) == 0 {
				t.Fatal("no sites found")
			}
			found := false
			for _, s := range res.Sites {
				if s.Transformed {
					t.Errorf("a stack-allocated make must be declined: %+v", s)
				}
				found = found || strings.Contains(s.Reason, "already keeps this allocation off the heap")
			}
			if !found {
				t.Errorf("no site declined for the stack filter: %+v", res.Sites)
			}
			if len(res.Files) != 0 {
				t.Errorf("nothing may be rewritten: %v", res.Files)
			}
		})
	}
	t.Run("heap-allocated", func(t *testing.T) {
		dir := copyTree(t, filepath.Join(closeoutDocs, "RT-003"))
		res := transformDir(t, dir, func(prog *load.Program) Options {
			o := passes{}.options(prog)
			o.StackAllocated = func(from, to token.Position) bool { return false }
			return o
		})
		// The program prints its own malloc count, so its output is
		// expected to differ once the buffer is hoisted: only eligibility
		// is asserted here.
		if kinds(res)[""] != 1 {
			t.Fatalf("an allocation the compiler puts on the heap stays eligible: %+v", res.Sites)
		}
	})
}

// TR-006 (contained): only packages built from exactly their Go source
// files are rewritten. A package with cgo is compiled from generated files,
// so an overlay of its sources is silently ignored; its sites decline.
func TestCgoPackageDeclines(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	if out, err := exec.Command("go", "env", "CGO_ENABLED").Output(); err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Skip("TR-006 regression skipped: cgo is disabled (CGO_ENABLED != 1)")
	}
	cc := os.Getenv("CC")
	if cc == "" {
		cc = "gcc"
	}
	if _, err := exec.LookPath(cc); err != nil {
		t.Skipf("TR-006 regression skipped: no C compiler (%s) on PATH", cc)
	}
	dir := copyTree(t, filepath.Join(closeoutDocs, "TR-006", "cgo"))
	for _, cfg := range closeoutConfigs {
		t.Run(cfg.name, func(t *testing.T) {
			res := transformDir(t, dir, cfg.p.options)
			if len(res.Sites) == 0 {
				t.Fatal("no sites found")
			}
			found := false
			for _, s := range res.Sites {
				if s.Transformed {
					t.Errorf("a site in a cgo package must decline: %+v", s)
				}
				found = found || strings.Contains(s.Reason, "cgo_package_overlay_unsupported")
			}
			if !found {
				t.Errorf("no site declined with cgo_package_overlay_unsupported: %+v", res.Sites)
			}
			if len(res.Files) != 0 {
				t.Errorf("nothing may be rewritten in a cgo package: %v", res.Files)
			}
		})
	}
	t.Run("control_no_cgo", func(t *testing.T) {
		dir := copyTree(t, filepath.Join(closeoutDocs, "TR-006", "control_no_cgo"))
		res := transformDir(t, dir, passes{}.options)
		if kinds(res)[""] != 1 {
			t.Fatalf("the same loop without cgo is rewritten: %+v", res.Sites)
		}
	})
}

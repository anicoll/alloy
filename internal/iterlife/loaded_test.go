package iterlife_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/load"
)

const loadedHead = `package main

type rec struct { n int; kid *rec }
type box struct { at *ref }
type maker struct{}
var c bool
var kept ref

func pick(v ref) *ref { tmp := v; var none ref; d := &none; if c { d = &tmp }; return d }
func up(v ref) *ref { return pick(v) }
func pair(v ref) (*ref, bool) { return pick(v), c }
func late(v ref) *ref { var tmp, none ref; tmp = v; d := &none; if c { d = &tmp }; e := &none; if !c { e = d }; return e }
func gen[T any](v T) *T { tmp := v; var none T; d := &none; if c { d = &tmp }; return d }
func (maker) pick(v ref) *ref { return pick(v) }
func load(p *ref) ref { return *p }
func boxed(v ref) box { return box{pick(v)} }
func list(v ref) []*ref { return []*ref{pick(v)} }
func twice(v ref) **ref { d := pick(v); return &d }
func captured(v ref) func() *ref { d := pick(v); return func() *ref { return d } }
func table(v ref) map[int]*ref { return map[int]*ref{0: pick(v)} }
func each(v ref) func(func(*ref) bool) { return func(yield func(*ref) bool) { yield(pick(v)) } }
func out(p *ref, v ref) { *p = v }
func outTwo(p **ref, v ref) { *p = pick(v) }
func size() int { return 3 }
`

// The number of loads through a followed value decides what a load yields. x is
// the iteration's storage, however it was put into memory and taken out again.
func TestLoadYieldsTheHeldReference(t *testing.T) {
	ways := []struct {
		name, code string
		followed   bool // a use that ends with the iteration is seen as such
	}{
		{"returned address", "x := *pick(b)", true},
		{"through two callees", "x := *up(b)", true},
		{"tuple", "d, _ := pair(b); x := *d", true},
		{"merged twice", "x := *late(b)", true},
		{"generic", "x := *gen(b)", true},
		{"method", "x := *maker{}.pick(b)", true},
		{"loaded by a callee", "x := load(pick(b))", true},
		{"address merged in the caller", "d := pick(b); if c { d = up(b) }; x := *d", true},
		{"struct field", "x := *boxed(b).at", false},
		{"slice of pointers", "x := *list(b)[0]", false},
		{"pointer to pointer", "x := **twice(b)", false},
		{"captured variable", "x := *captured(b)()", false},
		{"map of pointers", "x := *table(b)[0]", false},
		{"range over func", "var x ref; for d := range each(b) { x = *d }", false},
		{"out parameter", "var x ref; out(&x, b)", false},
		{"out parameter to a pointer", "var d *ref; outTwo(&d, b); x := *d", false},
	}
	keeps := []struct{ name, before, code, after string }{
		{"used", "", "_ = x", ""},
		{"carried", "var got ref", "if i == 0 { got = x }; println(got == nil)", ""},
		{"after the loop", "var got ref", "if i == 1 { got = x }", "println(got == nil)"},
		{"stored", "", "kept = x", ""},
		{"returned", "", "if i == 1 { return x }", ""},
		{"compared", "var got ref", "if same(got, x) { println() }; got = x", ""},
	}
	kinds := []struct{ name, decl, alloc string }{
		{"buffer", "type ref = []byte\nfunc same(a, b ref) bool { return &a[0] == &b[0] }\n", "b := make([]byte, size())"},
		{"record", "type ref = *rec\nfunc same(a, b ref) bool { return a == b }\n", "b := &rec{n: i}"},
		{"records", "type ref = []rec\nfunc same(a, b ref) bool { return &a[0] == &b[0] }\n", "b := make([]rec, size())"},
	}
	for _, kind := range kinds {
		t.Run(kind.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			// A package for each way: the callers of a shared helper are merged.
			type key struct{ way, keep int }
			at := map[string]key{}
			write := func(name, text string) {
				name = filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", "module m\n\ngo 1.24\n")
			for w, way := range ways {
				for k, keep := range keeps {
					name := "w" + string(rune('a'+w)) + string(rune('a'+k))
					at["m/"+name] = key{w, k}
					write(name+"/main.go", loadedHead+kind.decl+"func main() { run() }\nfunc run() ref {\n"+keep.before+
						"\nfor i := range 4 {\n"+"_ = i\n"+kind.alloc+"\n"+way.code+"\n"+keep.code+"\n}\n"+keep.after+"\nreturn nil\n}\n")
				}
			}
			prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"./..."}})
			if err != nil {
				t.Fatal(err)
			}
			g := flow.Build(prog)
			sums, n := effects.ComputeAll(g), 0
			for _, s := range g.AllocSites() {
				if s.Function.Name() != "run" || !s.InLoop || !strings.HasPrefix(filepath.Base(s.Position), "main.go") {
					continue
				}
				v := iterlife.Analyse(g, s, sums)
				if v.Eligibility == iterlife.NotApplicable || s.Value.Name() == "" || v.Loop == nil {
					continue
				}
				k := at[s.Function.Pkg.Pkg.Path()]
				way, keep := ways[k.way], keeps[k.keep]
				n++
				want := iterlife.Ineligible
				if keep.name == "used" && way.followed {
					want = iterlife.Static
				}
				if v.Eligibility != want {
					t.Errorf("%s, %s: %s (%s), want %s", way.name, keep.name, v.Eligibility, reasonCodes(v), want)
				}
			}
			if n < len(ways)*len(keeps) {
				t.Errorf("%d sites, want %d", n, len(ways)*len(keeps))
			}
		})
	}
}

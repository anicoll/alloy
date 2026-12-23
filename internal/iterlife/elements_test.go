package iterlife

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func graphOf(t *testing.T, src string) *flow.Graph {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return flow.Build(prog)
}

// A callee may return a slice with a reference to the storage among its
// elements, in an array of its own. append and copy move the elements, and the
// reference with them.
func TestMovedElementsMayBeReferences(t *testing.T) {
	const head = `package main

type rec struct { n int; kids [2]*rec }
var c bool

func among(r *rec) []*rec { x := *r; y := r.kids[0]; if c { y = r }; x.kids[0] = y; return x.kids[:] }

func main() {
	got := make([]*rec, 2)
	for i := range 4 {
		b := &rec{n: i}
		`
	for _, tc := range []struct{ name, code, want, reason string }{
		{"measured", `println(len(among(b)))`, Static, ""},
		{"copied", `if i == 0 { copy(got, among(b)) }`, Ineligible, "alias_stored"},
		{"appended", `if i == 0 { got = append(got[:0], among(b)...) }`, Ineligible, "alias_stored"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := graphOf(t, head+tc.code+"\n\t}\n\tprintln(got[0] == nil)\n}\n")
			sums, found := effects.ComputeAll(g), false
			for _, s := range g.AllocSites() {
				if s.Function.Name() != "main" || !s.InLoop || !IsRecordSite(s) {
					continue
				}
				found = true
				v := Analyse(g, s, sums)
				if v.Eligibility != tc.want || tc.reason != "" && v.Reasons[0].Code != tc.reason {
					t.Errorf("%s %+v, want %s %s", v.Eligibility, v.Reasons, tc.want, tc.reason)
				}
			}
			if !found {
				t.Error("no site")
			}
		})
	}
}

// Storage without references yields none. If the number of a value says that a
// load reads such storage and the load still gives a reference, the number is
// wrong, and what it gives is followed.
func TestLoadDoubtsANumberThatIsTooSmall(t *testing.T) {
	g := graphOf(t, `package main

var c bool

func main() {
	for i := range 4 {
		b := make([]byte, i+1)
		var none []byte
		p := &none
		if c { p = &b }
		println(len(*p))
	}
}
`)
	for _, s := range g.AllocSites() {
		if _, ok := s.Instr.(*ssa.MakeSlice); !ok {
			continue
		}
		for _, b := range s.Function.Blocks {
			for _, ins := range b.Instrs {
				u, ok := ins.(*ssa.UnOp)
				if !ok || !flow.CarriesStorage(u.Type()) {
					continue
				}
				a := &analysis{g: g, site: s, set: map[ssa.Value]int{u.X: 0}, v: &Verdict{}}
				a.load(u.X, u)
				if a.set[u] != flow.AnyLoads {
					t.Errorf("%s is not followed with any number of loads", u)
				}
				return
			}
		}
	}
	t.Error("no load found")
}

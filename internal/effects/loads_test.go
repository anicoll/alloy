package effects_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// loadsSrc has functions whose last result comes from the first parameter. The
// number at the end of a name is how many loads through the result may still
// yield the parameter; X is for any number.
const loadsSrc = `package main

import "iter"

type rec struct { v []byte; kid *rec }
type self *self
var c bool

func same0(v []byte) []byte { return v }
func part0(v []byte) []byte { return v[1:] }
func elem0(v []byte) *byte { return &v[0] }
func field0(r *rec) *[]byte { return &r.v }
func child0(r *rec) *rec { return r.kid }
func loaded0(p *[]byte) []byte { return *p }
func back0(v []byte) []byte { x := v; p := &x; return *p }
func again0(r *rec) *rec { x := r.kid; p := &x; return *p }
func cell1(v []byte) *[]byte { x := v; return pass1(&x, v) }
func pass1(p *[]byte, v []byte) *[]byte { x := v; d := &x; if c { d = p }; return d }
func merged1(v []byte) *[]byte { x := v; var n []byte; d := &n; if c { d = &x }; return d }
func late1(v []byte) *[]byte { var x []byte; x = v; d := &x; *d = v; if c { d = nil }; return d }
func up1(v []byte) *[]byte { return merged1(v) }
func pair1(v []byte) (int, *[]byte) { return 1, merged1(v) }
func named1(v []byte) (n int, p *[]byte) { p = merged1(v); return }
func gen1[T any](v T) *T { x := v; var n T; d := &n; if c { d = &x }; return d }
func (rec) method1(v []byte) *[]byte { return merged1(v) }
func down0(v []byte) []byte { return *up1(v) }
func through0(r *rec) **rec { x := r.kid; var n *rec; d := &n; if c { d = &x }; return d }
func twoLevels2(v []byte) **[]byte { x := v; d := &x; var n *[]byte; q := &n; if c { q = &d }; return q }
func copied1(r *rec) **rec { x := *r; y := r.kid; if c { y = r }; x.kid = y; return &x.kid }
func loopX(p self) self { x := p; for range 9 { y := x; if c { x = &y } }; return x }

var _ iter.Seq[int]

func main() {
	b, r := []byte{1}, &rec{}
	same0(b); part0(b); elem0(b); field0(r); child0(r); loaded0(&b); back0(b); again0(r); cell1(b); merged1(b); late1(b)
	up1(b); pair1(b); named1(b); gen1(b); gen1(r); rec{}.method1(b); down0(b); through0(r); twoLevels2(b); copied1(r); loopX(nil)
}
`

// A result is an argument, or the address of memory that holds one: the caller
// must know which, because a load through the second yields the argument.
func TestResultLoads(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": loadsSrc} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for fn, s := range effects.ComputeAll(flow.Build(prog)) {
		name, _, _ := strings.Cut(fn.Name(), "[")
		want, ok := map[byte]int{'0': 0, '1': 1, '2': 2, 'X': flow.AnyLoads}[name[len(name)-1]]
		if !ok || fn.Parent() != nil {
			continue
		}
		result, param := fn.Signature.Results().Len()-1, 0
		switch {
		case name == "pass1":
			param = 1
		case fn.Signature.Recv() != nil:
			param = 1
		}
		if !s.ReturnsArgAsResult(result, param) || s.Params[param].Retained {
			// Not every way is followed; then the argument counts as kept.
			if len(s.Params) <= param || !s.Params[param].Retained {
				t.Errorf("%s: the result is not from the parameter: %+v", fn, s)
			}
			t.Logf("%s: retained", fn)
			continue
		}
		n++
		if got := s.ResultLoads(result, param); got < want || want == 0 && got > 0 {
			t.Errorf("%s: %d loads, want %d", fn, got, want)
		} else if got != want {
			t.Logf("%s: %d loads, at least %d", fn, got, want)
		}
	}
	if n < 17 {
		t.Errorf("%d functions looked at", n)
	}
}

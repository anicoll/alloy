package flow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/load"
)

// Every function keep* leaves its first argument in memory that outlives the
// call or that the walk does not follow, through an address that may also be
// that of a followed variable. Every function drop* stores it in followed
// variables only.
const insideSrc = `package main

type rec struct {
	n     int
	next  *rec
	child *kid
	bufs  [][]byte
}
type kid struct{ parent *rec }
type two struct{ x, y []byte }
type self *self
type node struct{ next *node }

var (
	kept  []byte
	other []byte
	c     bool
	table [4][]byte
	recs  *rec
	top   *kid
	loop  self
	list  *node
)

func keepPhi(b []byte) { cur := b; dst := &cur; if c { dst = &kept }; *dst = cur }
func keepLoop(b []byte) { cur := b; dst := &cur; for range 2 { *dst = cur; dst = &kept } }
func keepNested(b []byte) { cur := b; dst := &cur; if c { if len(b) > 1 { dst = &kept } else { dst = &table[1] } }; *dst = cur }
func keepUnfollowed(b []byte) { cur := b; var o []byte; dst := &cur; if c { dst = &o }; *dst = cur; kept = o }
func keepOut(b []byte, o *[]byte) { cur := b; dst := &cur; if o != nil { dst = o }; *dst = cur }
func keepStructCell(b []byte, o *two) { t := two{}; t = two{y: other}; p := &t.x; *p = b; if c { p = &o.x }; *p = b }
func keepArrayCell(b []byte, i int) { cur := b; dst := &cur; if c { dst = &table[i] }; *dst = cur }
func keepReturned(b []byte) { *pick(b) = b }
func pick(b []byte) *[]byte { x := b; p := &x; if c { p = &kept }; return p }
func keepReturnedPair(b []byte) { p, _ := pair(b); *p = b }
func pair(b []byte) (*[]byte, int) { x := b; p := &x; if c { p = &kept }; return p, 1 }
func keepChosen(b []byte) { cur := b; *choose(&cur, &kept) = b }
func choose(p, q *[]byte) *[]byte { if c { return q }; return p }
func keepCaptured(b []byte) { cur := b; dst := &cur; if c { dst = &kept }; go func() { *dst = b }() }
func keepPointerCell(b []byte) { cur := b; p := &cur; go func() { p = &kept }(); *p = b }
func keepOtherRecord(r *rec) { q := r; if c { q = recs }; q.next = r }
func keepOtherElement(r *rec) { q := &r.bufs; if c { q = &recs.bufs }; (*q)[0] = r.bufs[0]; if c { recs = r } }
func keepLoadedOther(r *rec) { q := r; if c { q = recs }; q.child.parent = r }
func keepAsserted(r *rec) { var v any = r; if c { v = recs }; v.(*rec).next = r }
func keepLooked(r *rec) { m := map[int]*rec{0: recs}; q := r; if c { q = m[0] }; q.next = r }
func keepConverted(r *node) { q := r; if c { q = list }; type n2 node; (*n2)(q).next = r }
func keepSelf(p self) { q := p; if c { q = loop }; *q = p }
func keepIdentity(r *rec) { same(r, recs).next = r }
func same(r, q *rec) *rec { if c { return q }; return r }
func keepDeepReturn(r *rec) { a1(r).next = r }
func a1(r *rec) *rec { return a2(r) }
func a2(r *rec) *rec { return a3(recs, r) }
func a3(q, r *rec) *rec { return same(r, q) }
func keepRecursive(r *rec) { rec1(r, 3).next = r }
func rec1(r *rec, n int) *rec { if n == 0 { return recs }; if n == 1 { return r }; return rec1(r, n-1) }

func dropCell(b []byte) { cur := b; dst := &cur; *dst = cur }
func dropTwo(b []byte) { x, y := b, b; dst := &x; if c { dst = &y }; *dst = b; _, _ = x, y }
func dropNil(b []byte) { x := b; dst := &x; if c { dst = nil }; *dst = b }
func dropLoop(b []byte) { x, y := b, b; p, q := &x, &y; for range 3 { *p = b; p, q = q, p } }
func dropNumber(b []byte) { n := len(b); p := &n; if c { p = &recs.n }; *p = len(b) }
func dropOwnField(r *rec) { r.next = r }
func dropOwnChild(r *rec) { r.child.parent = r }
func dropPhiOfSelf(r *rec) { q := r; if c { q = nil }; for range 2 { q.next = r; q = q.next } }

func main() {
	r, k := &rec{}, &kid{}
	b := []byte{1}
	keepPhi(b); keepLoop(b); keepNested(b); keepUnfollowed(b); keepOut(b, nil); keepStructCell(b, nil); keepArrayCell(b, 1)
	keepReturned(b); keepReturnedPair(b); keepChosen(b); keepCaptured(b); keepPointerCell(b)
	keepOtherRecord(r); keepOtherElement(r); keepLoadedOther(r); keepAsserted(r); keepLooked(r); keepConverted(nil); keepSelf(nil)
	keepIdentity(r); keepDeepReturn(r); keepRecursive(r)
	dropCell(b); dropTwo(b); dropNil(b); dropLoop(b); dropNumber(b); dropOwnField(r); dropOwnChild(r); dropPhiOfSelf(r)
	_ = k
}
`

func insideGraph(t *testing.T, src string) *Graph {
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
	return Build(prog)
}

func storeEscapes(tr *Trace) bool { return tr.HasBlockerCode("store_escape") }

// A store is internal only if every memory its address can denote is followed.
// Both kinds of walk must say so: the summary of a callee rests on the local one.
func TestStoreIsInternalOnlyIfEveryTargetIsFollowed(t *testing.T) {
	g := insideGraph(t, insideSrc)
	n := 0
	for _, fn := range g.Functions {
		keep := strings.HasPrefix(fn.Name(), "keep")
		if !keep && !strings.HasPrefix(fn.Name(), "drop") || fn.Parent() != nil {
			continue
		}
		n++
		for name, mode := range map[string]Mode{"local": LocalMode, "deep": DeepMode} {
			tr := g.TraceFrom(nil, map[ssa.Value][]string{fn.Params[0]: {"parameter"}}, mode)
			got := storeEscapes(tr)
			if mode == LocalMode {
				// Locally a call and a capture are left to the reader of the trace.
				got = got || len(tr.Captures) > 0 || len(tr.Edges) > 0 || len(tr.Blockers) > 0
			}
			if got != keep {
				t.Errorf("%s, %s: store_escape %v, blockers %+v", fn.Name(), name, got, tr.Blockers)
			}
		}
	}
	if n != 30 {
		t.Errorf("%d functions looked at", n)
	}
}

// In a deep walk a parameter stands for what the callers pass. A call that
// passes nothing tracked is another object's business.
func TestStoreThroughAMergedParameter(t *testing.T) {
	const head = `package main

type rec struct { n int; next *rec }
var recs *rec
var c bool
func link(a, b *rec) { a.next = b }
func pass(a, b *rec) { link(a, b) }
func via(f func(*rec)) { f(recs) }
`
	for _, tc := range []struct {
		name, src string
		keep      bool
	}{
		{"itself", `func f() { r := &rec{}; link(r, r) }
func main() { f() }`, false},
		{"another object in the same call", `func f() { r := &rec{}; link(recs, r) }
func main() { f() }`, true},
		{"itself in one call, another in the next", `func f() { r := &rec{}; link(r, r); link(recs, r) }
func main() { f() }`, true},
		{"itself and another, one call down", `func f() { r := &rec{}; pass(r, r); pass(recs, r) }
func main() { f() }`, true},
		{"an unrelated call", `func f() { r := &rec{}; link(r, r) }
func main() { f(); link(recs, recs) }`, false},
		{"what a recursive function was given", `func f(p *rec) { r := &rec{}; p.next = r; if c { f(r) } }
func main() { f(recs) }`, true},
		{"what a caller of the maker was given", `func mk() *rec { return &rec{} }
func f(p *rec) { r := mk(); p.next = r; if c { f(r) } }
func main() { f(recs) }`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := insideGraph(t, head+tc.src+"\n")
			found := false
			for _, s := range g.AllocSites() {
				if a, ok := s.Instr.(*ssa.Alloc); !ok || !a.Heap {
					continue
				}
				found = true
				tr := g.TraceFrom(s, map[ssa.Value][]string{s.Value: {"alloc"}}, DeepMode)
				if got := storeEscapes(tr); got != tc.keep {
					t.Errorf("store_escape %v, want %v: %+v", got, tc.keep, tr.Blockers)
				}
			}
			if !found {
				t.Fatal("no allocation")
			}
		})
	}
}

// Without an answer the store is not internal.
func TestStoreTargetsHaveABudget(t *testing.T) {
	g := insideGraph(t, insideSrc)
	for _, fn := range g.Functions {
		if fn.Name() != "dropTwo" {
			continue
		}
		tr := g.TraceFrom(nil, map[ssa.Value][]string{fn.Params[0]: {"parameter"}}, LocalMode)
		if len(tr.inside) == 0 {
			t.Fatal("no store to judge")
		}
		for budget, want := range map[int]bool{1: false, denotesBudget: true} {
			d := &denotes{g: g, tr: tr, budget: budget, root: &frame{seen: map[ssa.Value]bool{}}}
			if got := d.only(tr.inside[len(tr.inside)-1].ins.Addr, d.root); got != want {
				t.Errorf("budget %d: %v", budget, got)
			}
		}
	}
}

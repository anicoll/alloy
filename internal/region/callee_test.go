package region_test

import (
	"slices"
	"testing"
)

// The region analysis has to see by itself how storage outlives its iteration,
// whatever the shared decision (authorise) says. y does, or may for all that the
// sets say, in every case that is marked false.
func TestEveryPathOutOfAnIteration(t *testing.T) {
	const head = `package main

import ("os"; "unsafe")

type T struct { next *T; b []byte }
type U struct { b []byte }

var _ unsafe.Pointer
var c bool
var kept, spare []byte
var gt *T
var gp *[]byte
var list [][]byte
var hook func(**[]byte)
var hookList func(*[][]byte)

func size() int { return 3 }
func wrap(p *any) { x := *p; *p = &x }
func wrapRec(p *any, n int) { if n == 0 { return }; x := *p; *p = &x; wrapRec(p, n-1) }
func alloc(p **[]byte) { *p = new([]byte) }
func allocRec(p **[]byte, n int) { if n == 0 { *p = new([]byte); return }; allocRec(p, n-1) }
func allocBy(p **[]byte) { alloc(p) }
func allocTwo(p, q **[]byte) { x := new([]byte); *p = x; *q = x }
func allocMap(p *map[int][]byte) { *p = map[int][]byte{} }
func allocList(p *[][]byte) { *p = make([][]byte, 1, 4) }
func allocKept(p **[]byte) { gp = new([]byte); *p = gp }
func put(p *[]byte, v []byte) { *p = v }
func twin(v []byte) (*[]byte, *[]byte) { return &v, &v }
func same() (*T, *T) { t := &T{}; return t, t }
func argOrNew(p *[]byte) (*[]byte, *[]byte) { x := new([]byte); if c { return p, x }; return x, x }
func box(p *T) *U { return &U{p.b} }
func boxed(p *[]byte) *U { return &U{*p} }
func boxInto(q **[]byte, p *[]byte) { x := *p; *q = &x }
func deep(p **[]byte, v []byte) { **p = v }
func next(p *T, v []byte) { p.next.b = v }
func hidden(p *T, v []byte) { t := &T{}; p.next = t; p.next.b = v; gt = t }
func hiddenTwo(p, q *T, v []byte) { t := &T{}; p.next = t; q.next.b = v; gt = t }
func shown(p *T, v []byte) *T { t := &T{}; p.next = t; p.next.b = v; return t }
func hiddenVar(p **[]byte, v []byte) { x := new([]byte); *p = x; **p = v; gp = x }
func shownVar(p **[]byte, v []byte) *[]byte { x := new([]byte); *p = x; **p = v; return x }

func add(p *T) *T { t := &T{}; p.next = t; return t }
func addVar(p **[]byte) *[]byte { x := new([]byte); *p = x; return x }
func hiddenRead(p *T, v []byte) { t := &T{}; p.next = t; p.next.b = v; kept = t.b }
func allocShown(p **[]byte) { x := new([]byte); *p = x; gp = x }
func show(b []byte) { println(b[0]) }
func lateStore(v []byte) { var q *[]byte; defer deep(&q, v); hook(&q) }
func addBehind(p *T) *T { t := &T{}; p.next = t; return &T{next: t} }
func withKept() *T { n := &T{}; gt = n; return &T{next: n} }
func onKept() *T { n := &T{}; gt = &T{next: n}; return n }
func overKept() *T { return &T{next: gt} }
func overKeptVar() **[]byte { q := &kept; return &q }
func linked() (*T, *T) { n := &T{}; return &T{next: n}, n }
func variable() *[]byte { return new([]byte) }

func replaceRec(p **[]byte, n int) { if n == 0 { *p = &spare; return }; replaceRec(p, n-1) }
func deepRec(p **[]byte, v []byte, n int) { if n == 0 { **p = v; return }; deepRec(p, v, n-1) }
func heldRec(v []byte, n int) *[]byte { if n == 0 { return &v }; return heldRec(v, n-1) }
func holdRec(p **[]byte, v []byte, n int) { if n == 0 { *p = &v; return }; holdRec(p, v, n-1) }
func twinRec(n int) (*[]byte, *[]byte) { if n == 0 { return twin(nil) }; return twinRec(n-1) }
func otherRec(p *[]byte, n int) *[]byte { if n == 0 { return &kept }; return otherRec(p, n-1) }
func first(p **[]byte) *[]byte { return *p }
func kept2(v []byte) **[]byte { d := &v; if c { d = &kept }; return &d }

type P struct { p *[]byte }
type Q struct { next *Q; p *[]byte; pp **[]byte }
var gQ *Q
var gAny any
var hookQ func(*Q)
func keep(p *Q) { gQ = p }
func putBehind(q *Q, p *[]byte) { q.next.p = p }
var gP *P

func main() {
	var got []byte
	for i := range 3 {
		x := make([]byte, size())
		y := make([]byte, size())
		z := make([]byte, size())
		x[0], y[0], z[0] = 1, byte(i), 2
		`
	for _, tc := range []struct {
		name, body string
		cohort     bool
	}{
		{"used", `var v any = y; wrap(&v); var q *[]byte; alloc(&q); println(v != nil, q != nil)`, true},
		{"held by what a callee allocates", `var q *[]byte; alloc(&q); put(q, y); println(len(*q))`, true},
		{"stored into itself", `var v any = y; wrap(&v); if i == 0 { got = (*(v.(*any))).([]byte) }`, false},
		{"stored into itself by a recursion", `var v any = y; wrapRec(&v, 2); if i == 0 { got = (*(v.(*any))).([]byte) }`, false},
		{"allocated by a callee", `var q *[]byte; alloc(&q); put(q, y); if i == 0 { got = *q }`, false},
		{"allocated by a callee, stored here", `var q *[]byte; alloc(&q); *q = y; if i == 0 { got = *q }`, false},
		{"allocated by a callee's callee", `var q *[]byte; allocBy(&q); put(q, y); if i == 0 { got = *q }`, false},
		{"allocated by a recursion", `var q *[]byte; allocRec(&q, 2); put(q, y); if i == 0 { got = *q }`, false},
		{"allocated for two variables", `var q, r *[]byte; allocTwo(&q, &r); put(q, y); if i == 0 { got = *r }`, false},
		{"allocated behind a variable", `var q *[]byte; p := &q; alloc(p); put(*p, y); if i == 0 { got = *q }`, false},
		{"map allocated by a callee", `var m map[int][]byte; allocMap(&m); m[0] = y; if i == 0 { got = m[0] }`, false},
		{"slice allocated by a callee", `var l [][]byte; allocList(&l); copy(l, [][]byte{y}); if i == 0 { got = l[0] }`, false},
		{"slice with room allocated by a callee", `var l [][]byte; allocList(&l); _ = append(l, y); if i == 0 { got = l[:2][1] }`, false},
		{"allocated and kept by a callee", `var q *[]byte; allocKept(&q); put(q, y)`, false},
		{"put there by an unknown function", `var q *[]byte; hook(&q); put(q, y)`, false},
		{"stored where an unknown function put it", `var q *[]byte; hook(&q); *q = y`, false},
		{"replaced by an unknown function", `var v []byte; q := &v; hook(&q); *q = y`, false},
		{"replaced behind a variable", `var v []byte; q := &v; p := &q; r := &p; if i == 9 { println(r) }; hook(*r); *q = y`, false},
		{"replaced by a closure", `var v []byte; q := &v; func() { q = &spare }(); *q = y`, false},
		{"replaced by a callee", `var v []byte; q := &v; func(p **[]byte) { *p = &spare }(&q); *q = y`, false},
		{"one variable returned twice", `a, b := twin(nil); *a = y; if i == 0 { got = *b }`, false},
		{"one allocation returned twice", `a, b := same(); a.b = y; if i == 0 { got = b.b }`, false},
		{"returned beside an argument", `var v []byte; a, b := argOrNew(&v); *a = y; if i == 0 { got = *b }`, false},
		{"moved out of a struct", `t := &T{b: y}; r := box(t); if i == 0 { got = r.b }`, false},
		{"moved out of a variable", `v := y; r := boxed(&v); if i == 0 { got = r.b }`, false},
		{"moved to another variable", `v := y; var q *[]byte; boxInto(&q, &v); if i == 0 { got = *q }`, false},
		{"stored behind an argument", `var v []byte; q := &v; deep(&q, y); if i == 0 { got = v }`, false},
		{"stored behind an argument, in a struct", `n := &T{}; t := &T{next: n}; next(t, y); if i == 0 { got = n.b }`, false},
		{"stored behind an argument, in a package variable", `t := &T{next: gt}; next(t, y)`, false},
		{"stored behind an argument, in a package variable through a variable", `q := &kept; deep(&q, y)`, false},
		{"stored in what was stored before", `hidden(&T{}, y)`, false},
		{"stored in what was stored before, by another name", `t := &T{}; hiddenTwo(t, t, y)`, false},
		{"stored in what was stored before and returned", `t := shown(&T{}, y); if i == 0 { got = t.b }`, false},
		{"stored in what a variable got before", `var q *[]byte; hiddenVar(&q, y)`, false},
		{"stored in what a variable got before and returned", `var q *[]byte; r := shownVar(&q, y); if i == 0 { got = *r }`, false},
		{"stored in an argument and read from the result", `var q *[]byte; r := addVar(&q); *q = y; if i == 0 { got = *r }`, false},
		{"stored in a result and read from the argument", `var q *[]byte; r := addVar(&q); *r = y; if i == 0 { got = *q }`, false},
		{"stored in an argument's struct and read from the result", `t := &T{}; r := add(t); t.next.b = y; if i == 0 { got = r.b }`, false},
		{"stored in what was stored before and read there", `hiddenRead(&T{}, y)`, false},
		{"allocated by a callee that keeps the address", `var q *[]byte; allocShown(&q); *q = y`, false},
		{"appended to what an unknown function put there", `var l [][]byte; hookList(&l); l2 := append(l, y); println(len(l2))`, false},
		{"used by a deferred call", `defer show(y)`, false},
		{"stored by a deferred call of a callee", `lateStore(y)`, false},
		{"stored through a variable that nothing sets", `var q *[]byte; println(&q != nil); *q = y`, false},
		{"stored by a callee through a variable that nothing sets", `var q *[]byte; println(&q != nil); put(q, y)`, false},
		{"stored in a map that nothing sets", `var m map[int][]byte; println(&m != nil); m[0] = y`, false},
		{"copied to a slice that nothing sets", `var l [][]byte; println(&l != nil); copy(l, [][]byte{y})`, false},
		{"appended to memory made by a builtin", `l := append(unsafe.Slice(&list[0], 1)[:0], y); println(len(l))`, false},
		{"appended to memory at a number", `l := append((*(*[][]byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&list)))))[:0], y); println(len(l))`, false},
		{"stored behind the result and read from the argument", `t := &T{}; addBehind(t).next.b = y; if i == 0 { got = t.next.b }`, false},
		{"stored in a new struct that leads to a kept one", `withKept().next.b = y`, false},
		{"stored in what a kept struct leads to", `onKept().b = y`, false},
		{"stored behind a new struct", `overKept().next.b = y`, false},
		{"stored behind a new variable", `**overKeptVar() = y`, false},
		{"stored behind one result, read from another", `a, b := linked(); a.next.b = y; if i == 0 { got = b.b }`, false},
		{"stored in one result, read behind another", `a, b := linked(); b.b = y; if i == 0 { got = a.next.b }`, false},
		{"returned by a callee", `r := variable(); *r = y; if i == 0 { got = *r }`, false},
		{"stored by a callee behind what an unknown function put there", `var q *[]byte; hook(&q); deep(&q, y)`, false},
		{"stored by a deferred callee behind it", `var q *[]byte; defer deep(&q, y); hook(&q)`, false},
		{"stored where a callee found what an unknown function put there", `var q *[]byte; hook(&q); *first(&q) = y`, false},
		{"stored by a callee in what another may have put there", `deep(kept2(x), y)`, false},
		{"replaced by a recursion", `var v []byte; q := &v; replaceRec(&q, 2); *q = y`, false},
		{"stored behind an argument by a recursion", `var v []byte; q := &v; deepRec(&q, y, 2); if i == 0 { got = v }`, false},
		{"held in what a recursion returns", `r := heldRec(y, 2); if i == 0 { got = *r }`, false},
		{"held in what a recursion stores", `var q *[]byte; holdRec(&q, y, 2); if i == 0 { got = *q }`, false},
		{"returned twice by a recursion", `a, b := twinRec(2); *a = y; if i == 0 { got = *b }`, false},
		{"stored where a recursion may return a package variable", `var v []byte; *otherRec(&v, 2) = y`, false},
		{"in a variable of a kept struct", `var v []byte; t := &P{&v}; gP = t; v = y`, false},
		{"in a variable that a kept struct leads to", `var v []byte; t := &Q{next: &Q{p: &v}}; gQ = t; v = y`, false},
		{"in a variable four allocations behind", `var v []byte; t := &Q{next: &Q{next: &Q{next: &Q{p: &v}}}}; gQ = t; v = y`, false},
		{"in a variable behind a slice and a map", `var v []byte; t := []map[int]*Q{{1: {p: &v}}}; gAny = t; v = y`, false},
		{"in a variable behind a variable", `var v []byte; p := &v; t := &Q{next: &Q{pp: &p}}; gQ = t; v = y`, false},
		{"in a variable that an argument leads to", `var v []byte; keep(&Q{next: &Q{p: &v}}); v = y`, false},
		{"in a variable that a struct for an unknown function leads to", `var v []byte; hookQ(&Q{next: &Q{p: &v}}); v = y`, false},
		{"in a variable that a callee puts behind", `var v []byte; t := &Q{next: &Q{}}; putBehind(t, &v); gQ = t; v = y`, false},
		{"in a variable that a struct of this iteration leads to", `var v []byte; t := &Q{next: &Q{p: &v}}; v = y; println(len(*t.next.p))`, true},
		{"through a number", `var v []byte; *(*[]byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&v)))) = y; if i == 0 { got = v }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := cohortsOf(t, head+tc.body+"\n\t}\n\tprintln(len(got), len(os.Args))\n}\n")
			if !slices.Contains(got, "x") || !slices.Contains(got, "z") || slices.Contains(got, "y") != tc.cohort {
				t.Errorf("cohort of %v, want y in it: %v", got, tc.cohort)
			}
		})
	}
}

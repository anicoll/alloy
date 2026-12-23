package ownership

import (
	"go/types"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
)

const recordTypes = `
type child struct{ parent *rec; n int; p *int; slot **rec }
type base struct{ bc *child }
type rec struct {
	base
	n    int
	next *rec
	c    *child
	xs   []int
	ys   []*child
	arr  [2]*child
	v    any
	fn   func()
}
var (
	recs   []*rec
	kids   []*child
	arrs   [][2]*child
	anys   []any
	ints   []*int
	slices [][]int
	c1     bool
)
func keepKid(c *child)   { kids = append(kids, c) }
func kid(r *rec) *child  { return r.c }
func link(r *rec)        { r.next = r }
func adopt(r *rec)       { r.c.parent = r }
func adoptBy(r *rec)     { kid(r).parent = r }
func point(r *rec)       { r.c.p = &r.n }
func two(r, q *rec)      { r.next = q }
func first(a *[2]*child) *child { return a[0] }
func deref(p **rec) *rec { return *p }
func inner(r *rec) base { return r.base }
func box(r *rec)         { r.v = r }
func bind(r *rec)        { r.fn = r.run }
func (r *rec) run()      {}
func sum(xs []int) int   { t := 0; for _, x := range xs { t += x }; return t }
func hold(xs []int)      { slices = append(slices, xs) }
func total(r *rec) int   { t := 0; for i := range r.xs { t += r.xs[i] }; return t + len(r.xs) }
func set(r *rec, xs []int) { r.xs = xs }
type recp *rec
type rec2 rec
func addr(xs *[]int)     { slices = append(slices, *xs) }
`

// record returns the only allocation of a struct called name in fn.
func record(t *testing.T, s *Set, fn, name string) *flow.AllocSite {
	t.Helper()
	var found *flow.AllocSite
	for _, x := range s.ctx.AllocSites() {
		if a, ok := x.Instr.(*ssa.Alloc); !ok || !a.Heap {
			continue // a local variable
		}
		p, ok := x.Value.Type().Underlying().(*types.Pointer)
		if !ok || x.Function.Name() != fn {
			continue
		}
		if n, ok := p.Elem().(*types.Named); ok && n.Obj().Name() == name {
			if found != nil {
				t.Fatalf("%s allocates two %s", fn, name)
			}
			found = x
		}
	}
	if found == nil {
		t.Fatalf("%s allocates no %s", fn, name)
	}
	return found
}

// What a record's fields hold may outlive it; a reference to the record, or to
// a part of it, may not. The pairs differ in one step.
func TestLoadedValueIsNotTheStorage(t *testing.T) {
	const proof = "loaded_value_is_not_the_storage"
	for _, tc := range []struct{ name, body, open string }{
		{"pointer field", `keepKid(r.c)`, ""},
		{"address of a pointer field", `c := &child{}; c.slot = &r.next; keepKid(c)`, "store_escape"},
		{"slice field", `slices = append(slices, r.xs)`, ""},
		{"interface field", `anys = append(anys, r.v)`, ""},
		{"array field, copied", `arrs = append(arrs, r.arr)`, ""},
		{"array field, element", `kids = append(kids, r.arr[1])`, ""},
		{"array field, sliced", `kids = r.arr[:]`, "store_escape"},
		{"address of a scalar field", `ints = append(ints, &r.n)`, "store_escape"},
		{"address of an element behind a slice field", `ints = append(ints, &r.xs[0])`, ""},
		{"embedded struct, copied", `b := r.base; keepKid(b.bc)`, ""},
		{"whole record, copied", `q := *r; keepKid(q.c)`, ""},
		{"linked list", `r.next = recs[0]; recs[0] = r`, "store_escape"},
		{"append of the record", `recs = append(recs, r)`, "store_escape"},
		{"append of a field to itself", `r.xs = append(r.xs, r.n)`, ""},
		{"nil or the record", `q := r; if c1 { q = nil }; if q != nil { keepKid(q.c) }`, ""},
		{"the record or another", `q := r; if c1 { q = recs[0] }; keepKid(q.c)`, ""},
		{"the record or another, kept", `q := r; if c1 { q = recs[0] }; recs = append(recs, q)`, "store_escape"},
		// The summary of the callee says that it returns its argument.
		{"array field, by its address", `kids = append(kids, first(&r.arr))`, "store_escape"},
		{"a field or another variable", `p := &r.next; if c1 { p = &recs[0].next }; recs = append(recs, *p)`, ""},
		{"address of a field passed on", `recs = append(recs, deref(&r.next))`, "store_escape"},

		// The storage holds a reference to itself, so a load may yield it.
		{"itself in a field", `r.next = r; recs = append(recs, r.next)`, StoredInside},
		{"itself in a field, in a callee", `link(r); recs = append(recs, r.next)`, StoredInside},
		{"itself in a field, nothing kept", `link(r)`, StoredInside},
		{"itself in its child", `adopt(r); keepKid(r.c)`, StoredInside},
		{"itself in its child, the child kept under its own name", `c := &child{}; r.c = c; adopt(r); keepKid(c)`, StoredInside},
		{"itself in its child, through an accessor", `adoptBy(r); keepKid(r.c)`, "store_escape"},
		{"a field's address in its child", `point(r); keepKid(r.c)`, StoredInside},
		{"itself in its child, and a struct that a callee returns", `c := &child{}; r.c = c; adopt(r); inner(r); keepKid(c)`, HeldInAggregate + " " + StoredInside},
		{"itself through a second parameter", `two(r, r); recs = append(recs, r.next)`, "callee_retains " + StoredInside},
		{"itself in an interface field", `box(r); anys = append(anys, r.v)`, "callee_retains interface_box " + StoredInside},
		{"a method value in a field", `bind(r)`, "callee_retains captured closure_capture_escape spawn_in_sync_callee unmodelled_callee"},

		// A local variable holds the reference: loading from it is no load
		// from the storage.
		{"captured variable or a field", `p := r; q := &r.next; if c1 { q = &p }; f := func() { p = nil }; f(); recs = append(recs, *q)`, "captured closure_capture_escape store_escape"},
		{"captured variable", `p := r; f := func() { recs = append(recs, p) }; f()`, "captured closure_capture_escape store_escape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadSrc(t, recordTypes+"func f() {\n\tr := &rec{c: nil}\n\t"+tc.body+"\n}\nfunc main() { f(); total(nil) }\n")
			x := record(t, s, "f", "rec")
			facts := s.Allocation(x)
			d := s.Decide(facts, Operation{Strategy: Typed, At: x.Instr}, settled(Typed)...)
			if got := names(d.Open()); got != tc.open {
				t.Errorf("open %q, want %q", got, tc.open)
			}
			if tc.open != "" {
				return
			}
			if !slices.ContainsFunc(d.obligations, func(o Obligation) bool { return o.Proof == proof }) {
				t.Errorf("authorised without %s: %+v", proof, d.obligations)
			}
			// The proof is typed reuse's alone.
			if d := s.Decide(facts, Operation{Strategy: Regions, At: x.Instr}, settled(Regions)...); d.Authorised() {
				t.Error("regions may not use the proof")
			}
		})
	}
}

// The elements of a slice of references are loaded one by one or all at once.
func TestLoadedElementsAreNotTheStorage(t *testing.T) {
	for _, tc := range []struct{ name, body, open string }{
		{"one", `kids = append(kids, ps[0])`, ""},
		{"appended", `kids = append(kids, ps...)`, ""},
		{"a part appended", `kids = append(kids, ps[1:]...)`, ""},
		{"copied out", `q := make([]*child, 3); copy(q, ps); kids = q`, ""},
		{"copied in", `copy(ps, kids); keepKid(ps[0])`, ""},
		{"copied within", `copy(ps, ps[1:]); keepKid(ps[0])`, ""},
		{"cleared", `clear(ps); keepKid(ps[0])`, ""},
		{"appended to", `kids = append(ps, kids...)`, "append_may_replace store_escape"},
		{"appended to a part of itself", `kids = append(ps[:0], ps[1:]...)`, "append_may_replace store_escape"},
		{"the slice kept", `kids = ps[:1]`, "store_escape"},
		{"an element's address kept", `slot = &ps[0]`, "store_escape"},
		{"an element refers to the slice", `ps[0] = &child{slots: ps}; kids = append(kids, ps...)`, "store_escape"},
		{"a callee puts the slice in its element", `fill(ps); kids = append(kids, ps...)`, StoredInside},
		{"copied into itself after that", `fill(ps); copy(ps, ps[1:])`, StoredInside},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadSrc(t, `
type child struct{ slots []*child }
var kids []*child
var slot **child
func n() int { return 3 }
func keepKid(c *child) { kids = append(kids, c) }
func fill(ps []*child) { ps[0].slots = ps }
func f() {
	ps := make([]*child, n())
	`+tc.body+`
}
func main() { f() }
`)
			var x *flow.AllocSite
			for _, y := range s.ctx.AllocSites() {
				if _, ok := y.Instr.(*ssa.MakeSlice); ok {
					x = y
				}
			}
			d := s.Decide(s.Allocation(x), Operation{Strategy: Typed, At: x.Instr}, settled(Typed)...)
			if got := names(d.Open()); got != tc.open {
				t.Errorf("open %q, want %q", got, tc.open)
			}
		})
	}
}

// The proof looks at the fact's own instruction: the same rule does not
// discharge a fact whose value is a reference to the storage.
func TestLoadedValueHoldsAtTheInstruction(t *testing.T) {
	s := loadSrc(t, recordTypes+`func f() { r := &rec{}; keepKid(r.c); recs = append(recs, r) }
func main() { f() }`)
	x := record(t, s, "f", "rec")
	f := s.Allocation(x)
	op := Operation{Strategy: Typed, At: x.Instr}
	discharged, kept := 0, 0
	for _, fact := range f.facts {
		if p := s.proofFor(f, fact, op); p != nil {
			discharged++
			fact.Value = f.value
			if s.proofFor(f, fact, op) != nil {
				t.Errorf("%s is discharged for the record itself", fact.Code)
			}
			continue
		}
		kept++
		fact.copyRule = loadedValue
		if s.proofFor(f, fact, op) != nil {
			t.Errorf("%s at %s is discharged although it is about the record", fact.Code, fact.Position)
		}
	}
	if discharged == 0 || kept == 0 {
		t.Errorf("%d facts discharged and %d not, want some of each", discharged, kept)
	}
	if aboutLoadedValue(s, &Facts{value: x.Value}, Fact{Instr: x.Instr}, op) {
		t.Error("holds without the walk that finds the references")
	}
}

// The array of a slice field is used again in place, so there the loaded value
// does refer to storage that is reused.
func TestFieldArrays(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"not used", `r.n = 1`, "xs ys"},
		{"length, range and element", `for i := range r.xs { r.n += r.xs[i] }; r.n += len(r.xs)`, "xs ys"},
		{"read by a callee of the record", `total(r)`, "xs ys"},
		{"read by a callee of the slice", `sum(r.xs)`, "xs ys"},
		{"kept", `slices = append(slices, r.xs)`, "ys"},
		{"kept by a callee", `hold(r.xs)`, "ys"},
		{"an element's address kept", `ints = append(ints, &r.xs[0])`, "ys"},
		{"an element's value kept", `kids = append(kids, r.ys[0])`, "xs ys"},
		{"a part kept", `slices = append(slices, r.xs[1:])`, "ys"},
		{"set to an array of someone else", `r.xs = slices[0]`, "ys"},
		{"set by a callee", `set(r, slices[0])`, "ys"},
		{"its address passed on", `addr(&r.xs)`, "ys"},
		{"the record copied", `q := *r; slices = append(slices, q.xs)`, ""},
		{"captured", `xs := r.xs; f := func() { sum(xs) }; f()`, "ys"},
		{"sent to a goroutine", `go sum(r.xs)`, "ys"},
		{"set through a named pointer type", `recp(r).xs = slices[0]`, ""},
		{"kept through a named pointer type", `slices = append(slices, recp(r).xs)`, ""},
		{"kept through another struct type", `slices = append(slices, (*rec2)(r).xs)`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadSrc(t, recordTypes+"func f() {\n\tr := &rec{c: nil}\n\t"+tc.body+"\n}\nfunc main() { f() }\n")
			var keep []string
			x := record(t, s, "f", "rec")
			s.reused[x.Instr] = true // the question here is about the array alone
			for _, d := range s.FieldArrays(s.Allocation(x)) {
				if d.Authorised() {
					keep = append(keep, d.Field)
				} else {
					checkRecord(t, d.Record(""))
				}
			}
			if got := strings.Join(keep, " "); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The array is used again only with its record: until a decision authorises
// reusing the record, every field declines.
func TestFieldArraysNeedTheRecord(t *testing.T) {
	for body, want := range map[string]bool{"r.n = 1": true, "recs = append(recs, r)": false} {
		s := loadSrc(t, recordTypes+"func f() {\n\tr := &rec{c: nil}\n\t"+body+"\n}\nfunc main() { f() }\n")
		x := record(t, s, "f", "rec")
		check := func(when string, want bool) {
			t.Helper()
			ds := s.FieldArrays(s.Allocation(x))
			if len(ds) == 0 {
				t.Fatalf("%s: no slice field", body)
			}
			for _, d := range ds {
				if d.Authorised() != want || !want && !strings.Contains(names(d.Open()), RecordNotReused) {
					t.Errorf("%s, %s: %s authorised %v, open %q", body, when, d.Field, d.Authorised(), names(d.Open()))
				}
			}
		}
		check("before", false)
		if d := s.Decide(s.Allocation(x), Operation{Strategy: Typed, At: x.Instr}, settled(Typed)...); d.Authorised() != want {
			t.Fatalf("%s: %v", body, d.Open())
		}
		check("after", want)
	}
}

// Storage without references has nothing to load, and its facts are the same
// for every strategy.
func TestLoadedValueNeedsReferences(t *testing.T) {
	s := loadSrc(t, helpers+`func f() { b := make([]byte, n()); use(b) }
func main() { f() }`)
	if f := s.Allocation(site(t, s, "f")); f.refs != nil {
		t.Errorf("a byte buffer has %d references that a load could yield", len(f.refs))
	}
}

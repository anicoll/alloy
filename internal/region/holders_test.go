package region_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/region"
)

// What a callee may do is assumed, not seen. It says nothing about which allocation
// is the root of a region, and everything that others may get at besides the root
// leaves the region unproven. In every case t is the root and c its child, unless it
// says something else.
func TestOnlyTheRootLetsOthersIn(t *testing.T) {
	const head = `package main

type T struct { a, b any; n *T; l []*T }

var g, h, k any
var gt *T
var hook func(*T)

func put(q *any, p any) { *q = p }
func putTwo(q, r *any, p any) { *r = p; *q = p }
func putKept(q *any, p any) { k = p; *q = p }
func link(p, q *T) { p.n = q }
func linkBehind(p, q *T) { if p.n != nil { p.n.n = q } }
func keep(p any) { k = p }
func keepNext(p *T) { gt = p.n }
func keepVia(p *T) { v := p; gt = v.n }
func keepFirst(l []*T) { gt = l[0] }
func keepOf(p struct{ x, y *T }) { gt = p.x }
func keepRec(p *T, n int) { if p == nil { return }; if n == 0 { gt = p; return }; keepRec(p.n, n-1) }
func putNext(q *any, p *T) { *q = p.n }
func steal() { if p, ok := g.(*T); ok { gt = p.n } }
func keepAndCall(p *T) { g = p; steal() }
func unlink(p *T) { p.n = nil }
func newKept(p *T) *T { t := &T{n: p}; gt = t; return t }
func newOverKept() *T { t := &T{}; gt = t; return &T{n: t} }
func newIn(p *T) *T { t := &T{}; p.n = t; return t }
func newOver(p *T) *T { return &T{n: p} }
func read(p *T) *T { return p.n }
func main() {}

func f(x int, a1, a2 *any, ap *T) *T {
	c := &T{}
	t := &T{n: c}
	_ = t
	`
	child, root := []string{region.CatEscapingChild}, []string{}
	for _, tc := range []struct {
		name, body string
		declines   []string // the categories that make closure or safety unknown
	}{
		{"root in a variable", `g = t; return nil`, root},
		{"root by a callee", `put(a1, t); return nil`, root},
		{"root by a callee, twice", `putTwo(a1, a2, t); return nil`, root},
		{"root by an assumed store", `linkBehind(ap, t); return nil`, root},
		{"child read by a callee", `if read(t) == nil { return nil }; g = t; return nil`, root},

		// The store into a1 is not one into c, which a1 leads to then.
		{"child, root by a callee", `put(a1, t); g = c; return nil`, child},
		{"child, root by a callee twice", `putTwo(a1, a2, t); g = c; return nil`, child},
		{"child, root by a callee that keeps it", `putKept(a1, t); g = c; return nil`, child},
		{"child, root by an assumed store", `linkBehind(ap, t); g = c; return nil`, child},
		{"child, root by a callee into a struct", `link(ap, t); g = c; return nil`, child},

		// The callee keeps what the root leads to, not the root.
		{"behind an argument", `keepNext(t); return nil`, child},
		{"behind an argument, through a variable", `keepVia(t); return nil`, child},
		{"behind an argument, in a recursion", `keepRec(t, 1); return nil`, child},
		{"behind an argument, in a parameter", `putNext(a1, t); return nil`, child},
		{"behind a slice", `t.l = []*T{c}; keepFirst(t.l); return nil`, child},
		{"behind an argument that the variable holds, too", `gt = t; keepNext(t); return nil`, child},
		// c may be all that leaves.
		{"one of two", `w := t; if x > 1 { w = c }; g = w; return nil`, child},
		{"one of two in an argument", `keepOf(struct{ x, y *T }{c, t}); return nil`, child},
		// That c leads to t is only assumed, and so is that gt holds t.
		{"root maybe behind the child", `put(a1, c); linkBehind(ap, t); keepNext(ap); keep(c); return nil`, child},

		// A cycle whose nodes do not all lead to each other.
		{"cycle", `c.n = t; g = t; return nil`, root},
		{"cycle, other node", `c.n = t; g = c; return nil`, root},
		{"cycle, returned", `c.n = t; return c`, root},
		{"cycle under a condition", `if x > 1 { c.n = t }; g = c; return nil`, child},
		{"cycle under a condition, whole", `if x > 1 { c.n = t }; g = t; return nil`, root},
		{"cycle, overwritten", `c.n = t; c.n = nil; g = c; return nil`, child},
		{"cycle, overwritten by a callee", `c.n = t; unlink(c); g = c; return nil`, child},
		{"cycle, overwritten through a variable", `c.n = t; p := &c.n; if x > 1 { p = &t.n }; *p = nil; g = c; return nil`, child},
		{"cycle that others can change", `c.n = t; g = c; keep(nil); return nil`, child},

		// Something new of a callee holds the child as well.
		{"held by a result", `g = newOver(c); return nil`, []string{region.CatEscapingChild, region.CatSpansRegions}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := regionOf(t, head+tc.body+"\n}\n", ":33:")
			want := region.Proven
			if len(tc.declines) > 0 {
				want = region.Unknown
			}
			if p.Properties.OwnershipClosure != want || want == region.Unknown && p.Properties.LifetimeSafety != want {
				t.Errorf("%+v, want closure %s: %+v", p.Properties, want, p.Declines)
			}
			for _, c := range []string{region.CatEscapingChild, region.CatSpansRegions} {
				if got := declines(p, c); got != slices.Contains(tc.declines, c) {
					t.Errorf("declined as %s: %v: %+v", c, got, p.Declines)
				}
			}
		})
	}
	// Whoever gets at t while f still runs may load c and keep it.
	for _, tc := range []struct{ name, body, closure string }{
		{"nothing runs after it", `keep(nil); g = t; return nil`, region.Proven},
		{"a callee finds it", `g = t; steal(); return nil`, region.Unknown},
		{"a callee finds it, in a loop", `for range x { steal(); g = t }; return nil`, region.Unknown},
		{"a deferred callee finds it", `defer steal(); g = t; return nil`, region.Unknown},
		{"a callee of a callee finds it", `keepAndCall(t); return nil`, region.Unknown},
		{"an unknown function gets it", `hook(t); return nil`, region.Unknown},
		{"another goroutine gets it", `go keep(t); return nil`, region.Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := regionOf(t, head+tc.body+"\n}\n", ":33:")
			if got := p.Properties; got.OwnershipClosure != tc.closure || got.LifetimeSafety != tc.closure {
				t.Errorf("%+v, want closure and safety %s: %+v", got, tc.closure, p.Declines)
			}
		})
	}
	// Here t is what a callee returns.
	for _, tc := range []struct {
		name, body, safety string
	}{
		{"new", `r := newOver(c); println(r); return nil`, region.Proven},
		{"new and returned", `r := newOver(c); return r`, region.Conditional},
		{"kept by the callee", `r := newKept(c); println(r); return nil`, region.Unknown},
		{"kept by the callee and returned", `r := newKept(c); return r`, region.Unknown},
		{"stored by the callee in an argument", `r := newIn(ap); return r`, region.Proven}, // it lives as long as ap,
		{"stored by the callee in a struct of this function", `r := newIn(c); println(r); return nil`, region.Proven},
		{"leads to what the callee kept", `r := newOverKept(); println(r.n); return nil`, region.Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := regionOf(t, head+tc.body+"\n}\n", ":35:")
			if p.Kind != region.KindConsumer || p.Properties.LifetimeSafety != tc.safety {
				t.Errorf("%s: %+v, want safety %s: %+v", p.Kind, p.Properties, tc.safety, p.Declines)
			}
		})
	}
}

// regionOf returns the region of f in src that has a root at line.
func regionOf(t *testing.T, src, line string) region.Plan {
	t.Helper()
	var found []region.Plan
	for _, p := range regionsOf(t, src) {
		if p.Function == "m.f" && p.Kind != region.KindCohort && slices.ContainsFunc(p.Roots, func(r string) bool { return strings.Contains(r, line) }) {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d regions with a root at %s", len(found), line)
	}
	return found[0]
}

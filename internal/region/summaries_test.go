package region

import (
	"fmt"
	gotypes "go/types"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
)

func contextOf(t *testing.T, src string) *analysis.Context {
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
	return analysis.Build(prog)
}

// What a recursion returns may be more than was seen, as long as the result of
// a call goes back into the result of its caller.
func TestResultOfARecursionIsOpen(t *testing.T) {
	const src = `package main

func made(n int) *int { if n == 0 { return new(int) }; return made(n-1) }
func ping(p *int, n int) *int { if n == 0 { return p }; return pong(p, n) }
func pong(p *int, n int) *int { return ping(p, n-1) }
func there(p *int, n int) *int { if n == 0 { return p }; return back(p) }
func back(p *int) *int { there(nil, 0); return p }
func main() { made(1); ping(nil, 1); there(nil, 1) }
`
	ctx := contextOf(t, src)
	open, n := map[string]bool{"made": true, "ping": true, "pong": true}, 0
	for fn, fi := range summarise(ctx.Graph, ctx.Summaries, func(*funcAnalysis) {}) {
		if fn.Signature.Results().Len() == 0 {
			continue
		}
		n++
		if !fi.settled || fi.other[0] != open[fn.Name()] {
			t.Errorf("%s: settled %v, other %v, want %v", fn, fi.settled, fi.other[0], open[fn.Name()])
		}
		if takes := len(fn.Params) > 0 && fn.Name() != "made"; takes != (len(fi.params[0]) == 1) {
			t.Errorf("%s: returns parameters %v", fn, fi.params[0])
		}
	}
	if n != 5 {
		t.Errorf("%d functions, want 5", n)
	}
}

// Every kind of fact about a recursion is passed on from pass to pass: each of
// these functions does one thing at the last level only.
func TestRecursionKeepsEveryFact(t *testing.T) {
	const src = `package main

type T struct { next *T; b []byte }

var kept *T

func esc(p *T, n int) { if n == 0 { kept = p; return }; esc(p, n-1) }
func fresh(n int) *T { if n == 0 { return &T{} }; return fresh(n-1) }
func other(n int) *T { if n > 0 { other(n-1) }; return kept }
func otherHeld(n int) *T { if n == 0 { return &T{next: kept} }; return otherHeld(n-1) }
func shared(n int) (*T, *T) { if n == 0 { t := &T{}; return t, t }; return shared(n-1) }
func params(p *T, n int) *T { if n == 0 { return p }; return params(p, n-1) }
func holds(p *T, n int) *T { if n == 0 { return &T{next: p} }; return holds(p, n-1) }
func stores(p, q *T, n int) { if n == 0 { q.next = p; return }; stores(p, q, n-1) }
func storesSelf(p *T, n int) { if n == 0 { p.next = p; return }; storesSelf(p, n-1) }
func heldStores(p, q *T, n int) { if n == 0 { q.next = &T{next: p}; return }; heldStores(p, q, n-1) }
func freshStores(p *T, n int) { if n == 0 { p.next = &T{}; return }; freshStores(p, n-1) }
func otherStores(p *T, n int) { if n == 0 { p.next = kept; return }; otherStores(p, n-1) }
func otherBehind(p *T, n int) { if n == 0 { p.next = &T{next: kept}; return }; otherBehind(p, n-1) }

func main() {
	esc(nil, 1); fresh(1); other(1); otherHeld(1); shared(1); params(nil, 1); holds(nil, 1); stores(nil, nil, 1)
	storesSelf(nil, 1); heldStores(nil, nil, 1); freshStores(nil, 1); otherStores(nil, 1); otherBehind(nil, 1)
}
`
	ctx := contextOf(t, src)
	has := map[string]func(*freshInfo) bool{
		"esc": func(fi *freshInfo) bool {
			return len(fi.esc[0]) > 0 && strings.HasSuffix(fi.esc[0][0].detail, "global m.kept")
		},
		"fresh":       func(fi *freshInfo) bool { return fi.fresh[0] },
		"other":       func(fi *freshInfo) bool { return fi.other[0] },
		"otherHeld":   func(fi *freshInfo) bool { return fi.otherHeld[0] },
		"shared":      func(fi *freshInfo) bool { return fi.shared[0] && fi.shared[1] },
		"params":      func(fi *freshInfo) bool { return len(fi.params[0]) == 1 },
		"holds":       func(fi *freshInfo) bool { return len(fi.holds[0]) == 1 },
		"stores":      func(fi *freshInfo) bool { return fi.stores[[2]int{itself(0), itself(1)}] },
		"storesSelf":  func(fi *freshInfo) bool { return fi.stores[[2]int{itself(0), itself(0)}] },
		"heldStores":  func(fi *freshInfo) bool { return fi.heldStores[[2]int{itself(0), itself(1)}] },
		"freshStores": func(fi *freshInfo) bool { return fi.freshStores[0] },
		"otherStores": func(fi *freshInfo) bool { return fi.otherStores[0] },
		"otherBehind": func(fi *freshInfo) bool { return fi.otherStores[0] },
	}
	n := 0
	for fn, fi := range summarise(ctx.Graph, ctx.Summaries, func(*funcAnalysis) {}) {
		if check := has[fn.Name()]; check != nil {
			n++
			if !check(fi) {
				t.Errorf("%s: the summary lacks what the last level does: %+v", fn.Name(), fi)
			}
		}
	}
	if n != len(has) {
		t.Errorf("%d functions, want %d", n, len(has))
	}
}

// The name of an instance may have anything in it. An escape is told from
// another by its kind, never by the text that names the callees on the way.
func TestEscapesAreNotToldApartByText(t *testing.T) {
	const src = `package main

var kept []byte

func f[T any](p []byte, x T, n int) { if n == 0 { kept = p; return }; g(p, x, n) }
func g[T any](p []byte, x T, n int) { v := p; f(v, x, n-1) }
func main() {
	var z struct { A int ` + "`json: \"a\" callee x: y`" + ` }
	f(nil, z, 3)
}
`
	ctx := contextOf(t, src)
	start := time.Now()
	n := 0
	for fn, fi := range summarise(ctx.Graph, ctx.Summaries, func(*funcAnalysis) {}) {
		if len(fn.TypeArgs()) == 0 {
			continue
		}
		n++
		if es := fi.esc[0]; len(es) != 2 || es[0].kind != escGlobal || !strings.Contains(es[0].detail, ": global m.kept") && es[0].detail != "global m.kept" ||
			es[1].kind != escUnknown || es[1].detail != recursion {
			t.Errorf("%s: %+v, want one escape to m.kept and one of the recursion", fn, es)
		}
	}
	if d := time.Since(start); n != 2 || d > 5*time.Second {
		t.Errorf("%d instances in %v", n, d)
	}
}

// If the summaries of a recursion did not settle, each would say everything.
func TestRecursionThatDoesNotSettleIsUnknown(t *testing.T) {
	const src = `package main

func f(p, q *[]byte, n int) (*[]byte, *[]byte) { if n == 0 { return p, nil }; return f(p, q, n-1) }
func main() { f(nil, nil, 1) }
`
	ctx := contextOf(t, src)
	for _, group := range callGroups(ctx.Graph) {
		if group[0].Name() != "f" {
			continue
		}
		info := map[*ssa.Function]*freshInfo{}
		limit := mostChanges(group)
		settle(ctx.Graph, group, ctx.Summaries, info, limit)
		if fi := info[group[0]]; len(fi.params[0]) != 1 || len(fi.stores) != 0 {
			t.Errorf("%d changes are not enough: %+v", limit, fi)
		}
		settle(ctx.Graph, group, ctx.Summaries, info, 0)
		fi := info[group[0]]
		if !fi.settled || len(fi.stores) != 36 || len(fi.heldStores) != 36 {
			t.Errorf("%+v", fi)
		}
		for i := range 6 {
			if len(fi.esc[i]) != 1 || !fi.freshStores[i] || !fi.otherStores[i] {
				t.Errorf("place %d: %+v", i, fi)
			}
		}
		for i := range 2 {
			if !fi.other[i] || !fi.otherHeld[i] || !fi.shared[i] || !fi.fresh[i] || !fi.kept[i] || !fi.keptBehind[i] || len(fi.params[i]) != 6 || len(fi.holds[i]) != 6 {
				t.Errorf("result %d: %+v", i, fi)
			}
		}
	}
}

// Two types of 7776 fields have few different ones.
func TestCompatibleIsQuick(t *testing.T) {
	nest := func(leaf gotypes.Type, depth int, last gotypes.Type) gotypes.Type {
		for i := range depth {
			var fields []*gotypes.Var
			for f := range 6 {
				fields = append(fields, gotypes.NewField(0, nil, fmt.Sprintf("f%d", f), leaf, false))
			}
			if i == depth-1 {
				fields = append(fields, gotypes.NewField(0, nil, "last", last, false))
			}
			leaf = gotypes.NewNamed(gotypes.NewTypeName(0, nil, fmt.Sprintf("T%d", i), nil), gotypes.NewStruct(fields, nil), nil)
		}
		return leaf
	}
	str, num := gotypes.Typ[gotypes.String], gotypes.Typ[gotypes.Int]
	start := time.Now()
	a, b := nest(str, 20, gotypes.NewPointer(num)), nest(num, 20, gotypes.NewPointer(gotypes.Typ[gotypes.Bool]))
	compatible := func(node, t gotypes.Type) bool { return typeCache{}.compatible(node, t, false) }
	if compatible(gotypes.NewPointer(a), b) || compatible(a, b) {
		t.Error("a pointer to int is taken for one to bool")
	}
	if !compatible(a, nest(num, 20, gotypes.NewPointer(num))) {
		t.Error("the pointers to int are not found")
	}
	// Too many different types to compare: anything goes.
	many := func(leaf gotypes.Type) gotypes.Type {
		var fields []*gotypes.Var
		for f := range 300 {
			fields = append(fields, gotypes.NewField(0, nil, fmt.Sprintf("f%d", f), gotypes.NewPointer(gotypes.NewArray(leaf, int64(f))), false))
		}
		return gotypes.NewStruct(fields, nil)
	}
	if !compatible(many(str), many(num)) {
		t.Error("two types of 300 different fields each are compared")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v", d)
	}
}

// A child that only the holder of its root holds as well is the same alias. One
// that something else holds too is not, whichever of the two is named.
func TestChildWithAnotherHolder(t *testing.T) {
	ctx := contextOf(t, `package main

type T struct { next *T }

var g, h *T

func same() { c := &T{}; t := &T{next: c}; g = t; g = c }
func other() { c := &T{}; t := &T{next: c}; g = t; g = c; h = c }
func otherFirst() { c := &T{}; t := &T{next: c}; h = c; g = c; g = t }
func variable() { c := &T{}; t := &T{next: c}; g = t; g = c; v := c; p := &v; go func(**T) {}(p) }
func root() { t := &T{next: &T{}}; g = t; h = t }
func main() { same(); other(); otherFirst(); variable(); root() }
`)
	want := map[string]string{"m.same": Proven, "m.other": Unknown, "m.otherFirst": Unknown, "m.variable": Unknown, "m.root": Proven}
	n := 0
	for _, p := range AnalyseWith(ctx, "test").Regions {
		if p.Kind != KindAggregate || len(p.Members) != 2 {
			continue
		}
		n++
		if got := p.Properties.OwnershipClosure; got != want[p.Function] {
			t.Errorf("%s: closure %s, want %s: %+v", p.Function, got, want[p.Function], p.ExternalAliases)
		}
	}
	if n != len(want) {
		t.Errorf("%d regions, want %d", n, len(want))
	}
}

// A child that something else holds as well is no alias of its root, however far the
// other holder is from it, and whichever of the stores comes first.
func TestChildWithAHiddenHolder(t *testing.T) {
	const head = `package main

type T struct { next *T; at **T }
type G struct { t *T }

var g, g2 *any
var h, h2 **T
var hh ***T
var g1, h1 *T
var pool = []*G{{}, {}}
var ch chan *G

func get(i int) *G { return pool[i] }
func putg(p *T) { g1 = p }
func puth(p *T) { h1 = p }
func putboth(p *T) { ORDER{g1 = p}{h1 = p} }
func putdeep(p *T) { v := p; w := &v; ORDER{h = w}{hh = &w} }
func putrec(p *T, n int) { if n == 0 { return }; ORDER{g1 = p}{h1 = p}; putrec(p, n-1) }
func puta(p *T, n int) { if n > 0 { ORDER{g1 = p}{putb(p, n-1)} } }
func putb(p *T, n int) { if n > 0 { ORDER{h1 = p}{puta(p, n-1)} } }
func main() {}
`
	cases := []struct{ name, body, want string }{
		// h leads to c only, g to t and to c. The order of the variables counts, too.
		{"behindFirst", `var w any; v := c; if x { w = &v } else { w = t }; ORDER{g = &w}{h = &v}`, Unknown},
		{"twoFirst", `var w any; v := c; var u any = &v; if x { w = &v } else { w = t }; ORDER{g = &w}{g2 = &u}`, Unknown},
		{"behind", `v := c; var w any; if x { w = &v } else { w = t }; ORDER{g = &w}{h = &v}`, Unknown},
		{"two", `v := c; var u any = &v; var w any; if x { w = &v } else { w = t }; ORDER{g = &w}{g2 = &u}`, Unknown},
		{"far", `v := c; p := &v; q := &p; var w any; if x { w = q } else { w = t }; ORDER{g = &w}{hh = q}`, Unknown},
		{"cycle", `var a, b any; a, b = &b, &a; v := c; if x { a = &v } else { b = t }; ORDER{g = &a}{h = &v}`, Unknown},
		{"moreBehind", `v := c; p := &v; var w any; if x { w = &p } else { w = t }; ORDER{h = p}{h2 = p}; g = &w`, Unknown},
		{"throughParameter", `v := c; var w any; if x { w = &v } else { w = t }; ORDER{*a1 = &w}{*a2 = &v}`, Unknown},
		{"twoCallees", `ORDER{putg(t)}{puth(c)}`, Unknown},
		{"threeCalls", `putg(t); ORDER{putg(c)}{puth(c)}`, Unknown},
		{"summaryOfTwo", `ORDER{g1 = t}{putboth(c)}`, Unknown},
		{"summaryOfTwoDeep", `ORDER{h = &t}{putdeep(c)}`, Unknown},
		{"recursion", `ORDER{g1 = t}{putrec(c, 2)}`, Unknown},
		{"mutualRecursion", `ORDER{g1 = t}{puta(c, 2)}`, Unknown},
		{"variables", `v, w := t, c; if x { v = c }; ORDER{h = &v}{h2 = &w}`, Unknown},
		{"eitherVariable", `v, w := t, c; p := &w; if x { p = &v }; ORDER{h = p}{h2 = &w}`, Unknown},
		{"eitherVariableDeep", `v, w := t, c; p := &w; if x { p = &v }; ORDER{hh = &p}{h2 = &w}`, Unknown},
		// Each holder of the child holds the root as well.
		{"same", `ORDER{g1 = t}{g1 = c}`, Proven},
		{"sameVariable", `v := t; if x { v = c }; ORDER{h = &v}{h = &v}`, Proven},
		{"rootOnly", `ORDER{g1 = t}{h1 = t}`, Proven},
		// What a callee returns need not be the same every time, nor what others reach.
		{"twoResults", `ORDER{get(0).t = t}{get(1).t = c}`, Unknown},
		{"twoReceived", `ORDER{(<-ch).t = t}{(<-ch).t = c}`, Unknown},
		// The first by name stands for the holders of the root.
		{"first", `ORDER{g1 = t}{h1 = t}; g1 = c`, Proven},
		{"notFirst", `ORDER{g1 = t}{h1 = t}; h1 = c`, Unknown},
	}
	order := regexp.MustCompile(`ORDER\{([^{}]*)\}\{([^{}]*)\}`)
	for _, as := range []string{"$1; $2", "$2; $1"} {
		src := head
		want := map[string]string{}
		for _, c := range cases {
			want["m."+c.name] = c.want
			src += "func " + c.name + "(x bool, a1, a2 *any) { c := &T{}; t := &T{next: c}; " + c.body + " }\n"
		}
		ctx := contextOf(t, order.ReplaceAllString(src, as))
		n := 0
		for _, p := range AnalyseWith(ctx, "test").Regions {
			w, ok := want[p.Function]
			if !ok || p.Kind != KindAggregate || len(p.Members) != 2 {
				continue
			}
			n++
			child := slices.ContainsFunc(p.Declines, func(d Decline) bool { return d.Category == CatEscapingChild })
			if p.Properties.OwnershipClosure != w || p.Properties.LifetimeSafety != w || child != (w == Unknown) {
				t.Errorf("%s, %s: %+v, want %s: %+v", p.Function, as, p.Properties, w, p.ExternalAliases)
			}
		}
		if n != len(want) {
			t.Errorf("%s: %d regions, want %d", as, n, len(want))
		}
	}
}

// A summary says what leaves behind something else, however far behind.
func TestSummaryOfWhatIsBehind(t *testing.T) {
	ctx := contextOf(t, `package main

type T struct { next *T; at **T; m map[int]*T }

var kept *T
var hook func(*T)

func param(p *T) { kept = &T{next: &T{m: map[int]*T{0: {at: &p}}}} }
func twice(p *T) { t := &T{next: p}; kept = t; hook(t) }
// In every recursion a leaves behind what is handed on for ever.
func result(p *T, n int) *T { if n == 0 { return nil }; a := &T{}; result(&T{next: &T{next: a}}, n-1); result(p, n-1); return a }
func main() { param(nil); twice(nil); result(nil, 1) }
`)
	n := 0
	for fn, fi := range summarise(ctx.Graph, ctx.Summaries, func(*funcAnalysis) {}) {
		var kinds []string
		for _, e := range fi.esc[0] {
			kinds = append(kinds, e.kind)
		}
		want := map[string][]string{"param": {escGlobal}, "twice": {escGlobal, escUnknown}, "result": {escUnknown}}[fn.Name()]
		if want == nil {
			continue
		}
		n++
		if !slices.Equal(kinds, want) || fn.Name() == "result" && !fi.other[0] {
			t.Errorf("%s: %v, want %v: %+v", fn, kinds, want, fi)
		}
	}
	if n != 3 {
		t.Errorf("%d functions, want 3", n)
	}
}

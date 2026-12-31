package lower

import (
	"fmt"
	"slices"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// A match becomes a decision tree: each row is one way an arm can match, as the
// refutable tests that are still open. A test is made once per path.

type test struct {
	place mir.Place
	key   string
	pat   hir.Pat // *hir.VariantPat or *hir.ConstPat
}

type row struct {
	arm   int
	tests []test
}

type binding struct {
	pat   *hir.BindPat
	place mir.Place
}

type matcher struct {
	c      *fn
	m      *hir.Match
	root   mir.Place
	arms   []*mir.Block // nil until an arm is reached
	binds  [][]binding
	noCase *mir.Block
}

func deref(p mir.Place, t *types.Type) mir.Place {
	return p.With(mir.Proj{Kind: mir.ProjDeref, Type: t})
}

func (c *fn) part(p mir.Place, t *types.Type, variant, i int) mir.Place {
	if t.Kind == types.Enum {
		return p.With(mir.Proj{Kind: mir.ProjVariant, V: variant, N: i, Type: t.Named.Variants[variant].Types[i]})
	}
	ft := func() *types.Type {
		if t.Kind == types.Tuple {
			return t.Elems[i]
		}
		return t.Named.Fields[i].Type
	}()
	return p.With(mir.Proj{Kind: mir.ProjField, N: i, Type: ft})
}

// expand lists the alternative sets of tests under which pat matches p.
func (c *fn) expand(p mir.Place, pat hir.Pat) [][]test {
	t := c.f.PlaceType(p)
	all := func(n int, sub func(i int) [][]test) [][]test {
		alts := [][]test{nil}
		for i := range n {
			var next [][]test
			for _, a := range alts {
				for _, b := range sub(i) {
					next = append(next, append(append([]test(nil), a...), b...))
				}
			}
			alts = next
		}
		return alts
	}
	key := func() string { return fmt.Sprint(p) + placeKey(p) }
	switch pat := pat.(type) {
	case *hir.TuplePat:
		return all(len(pat.Args), func(i int) [][]test { return c.expand(c.part(p, t, 0, i), pat.Args[i]) })
	case *hir.DerefPat:
		return c.expand(deref(p, t.Elem), pat.X)
	case *hir.OrPat:
		var alts [][]test
		for _, a := range pat.Alts {
			alts = append(alts, c.expand(p, a)...)
		}
		return alts
	case *hir.VariantPat:
		if len(t.Named.Variants) == 1 {
			return all(len(pat.Args), func(i int) [][]test { return c.expand(c.part(p, t, 0, i), pat.Args[i]) })
		}
		return [][]test{{{place: p, key: key(), pat: pat}}}
	case *hir.ConstPat:
		return [][]test{{{place: p, key: key(), pat: pat}}}
	}
	return [][]test{nil}
}

func placeKey(p mir.Place) string {
	s := fmt.Sprint(p.Local)
	for _, j := range p.Proj {
		s += fmt.Sprintf("/%d.%d.%d", j.Kind, j.V, j.N)
	}
	return s
}

func (c *fn) bindings(p mir.Place, pat hir.Pat, out *[]binding) {
	t := c.f.PlaceType(p)
	switch pat := pat.(type) {
	case *hir.BindPat:
		*out = append(*out, binding{pat, p})
	case *hir.TuplePat:
		for i, a := range pat.Args {
			c.bindings(c.part(p, t, 0, i), a, out)
		}
	case *hir.VariantPat:
		for i, a := range pat.Args {
			if i < len(t.Named.Variants[pat.Variant].Types) {
				c.bindings(c.part(p, t, pat.Variant, i), a, out)
			}
		}
	case *hir.DerefPat:
		c.bindings(deref(p, t.Elem), pat.X, out)
	}
}

func (c *fn) match(e *hir.Match, dst mir.Place) {
	mt := &matcher{c: c, m: e, arms: make([]*mir.Block, len(e.Arms)), binds: make([][]binding, len(e.Arms))}
	c.push(true)
	switch {
	case e.ByMove:
		id := c.temp(e.X.Type())
		c.into(e.X, mir.L(id))
		c.own(id) // for an early exit from a guard
		mt.root = mir.L(id)
	case isPlace(e.X):
		mt.root = c.place(e.X)
		for i, j := range mt.root.Proj { // arms must not move the scrutinee
			if j.Kind == mir.ProjIndex && j.Idx.Kind != mir.OpConst {
				mt.root.Proj[i].Idx = c.stable(j.Idx)
			}
		}
	default:
		if cp, ok := e.X.(*hir.Copy); ok {
			mt.root = c.place(cp.Place)
		} else {
			mt.root = mir.L(c.newTemp(e.X))
		}
	}
	var rows []row
	for i, a := range e.Arms {
		for _, tests := range c.expand(mt.root, a.Pat) {
			rows = append(rows, row{i, tests})
		}
		c.bindings(mt.root, a.Pat, &mt.binds[i])
	}
	mt.noCase = c.f.NewBlock()
	mt.tree(rows)
	var owned []item
	if e.ByMove { // from here each arm decides what happens to the value
		var rest []item
		for _, it := range c.discard() {
			if it.id == mt.root.Local {
				owned = append(owned, it)
			} else {
				rest = append(rest, it)
			}
		}
		c.push(true).items = rest
	}
	join := c.f.NewBlock()
	c.conds++
	for i, a := range e.Arms {
		if mt.arms[i] == nil {
			continue
		}
		c.b = mt.arms[i]
		c.cold[mt.arms[i]] = a.Cold
		mt.arm(i, a, dst)
		c.goTo(join)
	}
	c.b = mt.noCase
	if e.Exhaustive {
		c.term(&mir.Unreachable{})
	} else {
		for _, it := range owned {
			c.release(it)
		}
		c.goTo(join)
	}
	c.conds--
	c.b = join
	c.pop()
}

func (mt *matcher) arm(i int, a *hir.Arm, dst mir.Place) {
	c := mt.c
	fr := c.push(false)
	moved, refs := false, false
	for _, b := range mt.binds[i] {
		moved = moved || b.pat.Mode == hir.BindMove
		refs = refs || b.pat.Mode == hir.BindRef || b.pat.Mode == hir.BindRefMut
	}
	var rest func()
	if mt.m.ByMove {
		root := mt.root.Local
		switch {
		case !moved:
			fr.items = append(fr.items, item{id: root, drop: true, dead: true})
		default:
			rest = func() {
				c.dropRest(mt.root, a.Pat)
				c.emit(&mir.Forget{Local: root})
			}
			if refs {
				fr.items = append(fr.items, item{run: rest})
				rest = nil
			}
		}
	}
	for _, b := range mt.binds[i] {
		id := mt.declare(b)
		mt.bind(id, b)
		fr.items = append(fr.items, item{id: id, drop: true, dead: true})
	}
	if rest != nil {
		rest()
	}
	c.value(a.Body, dst)
	c.pop()
}

func (mt *matcher) declare(b binding) mir.LocalID {
	id := mt.c.variable(b.pat.Local)
	mt.c.locals[b.pat.Local] = mir.L(id)
	return id
}

func (mt *matcher) bind(id mir.LocalID, b binding) {
	c := mt.c
	t := c.f.PlaceType(b.place)
	switch b.pat.Mode {
	case hir.BindRef:
		c.assign(mir.L(id), &mir.Ref{Place: b.place})
	case hir.BindRefMut:
		c.assign(mir.L(id), &mir.Ref{Place: b.place, Mut: true})
	case hir.BindMove:
		if !isVoid(t) {
			c.assign(mir.L(id), &mir.Use{X: mir.Operand{Kind: mir.OpMove, Place: b.place, Type: t}})
		}
	default:
		if !isVoid(t) {
			c.assign(mir.L(id), &mir.Use{X: mir.Operand{Kind: mir.OpCopy, Place: b.place, Type: t}})
		}
	}
}

func moves(pat hir.Pat) bool {
	found := false
	walk(pat, func(n any) bool {
		if b, ok := n.(*hir.BindPat); ok && b.Mode == hir.BindMove {
			found = true
		}
		return true
	})
	return found
}

// dropRest drops the parts of p that the pattern did not move out.
func (c *fn) dropRest(p mir.Place, pat hir.Pat) {
	if b, ok := pat.(*hir.BindPat); ok && b.Mode == hir.BindMove {
		return
	}
	if !moves(pat) {
		c.drop(p)
		return
	}
	t := c.f.PlaceType(p)
	switch pat := pat.(type) {
	case *hir.TuplePat:
		for i, a := range pat.Args {
			c.dropRest(c.part(p, t, 0, i), a)
		}
	case *hir.VariantPat:
		for i, a := range pat.Args {
			if i < len(t.Named.Variants[pat.Variant].Types) {
				c.dropRest(c.part(p, t, pat.Variant, i), a)
			}
		}
	case *hir.DerefPat:
		c.dropRest(deref(p, t.Elem), pat.X)
		if t.Kind == types.Box {
			c.freeShell(p)
		}
	}
}

// tree emits code at the current block that picks among rows, which are in
// priority order.
func (mt *matcher) tree(rows []row) {
	c := mt.c
	if len(rows) == 0 {
		c.goTo(mt.noCase)
		return
	}
	if len(rows[0].tests) == 0 {
		mt.leaf(rows[0].arm, rows[1:])
		return
	}
	t := rows[0].tests[0]
	switch p := t.pat.(type) {
	case *hir.VariantPat:
		mt.variants(t, p, rows)
	case *hir.ConstPat:
		mt.constant(t, p, rows)
	}
}

func (mt *matcher) leaf(i int, rest []row) {
	c := mt.c
	if mt.arms[i] == nil {
		mt.arms[i] = c.f.NewBlock()
	}
	g := mt.m.Arms[i].Guard
	if g == nil {
		c.goTo(mt.arms[i])
		return
	}
	// The arm and the tests after a failed guard rely on what was tested, so the
	// guard must not change the scrutinee: a borrow of it is kept alive across
	// the guard. With exclusive bindings it is those that are kept.
	var keep []mir.LocalID
	mut := false
	for _, b := range mt.binds[i] {
		mut = mut || b.pat.Mode == hir.BindRefMut
	}
	if t := c.f.PlaceType(mt.root); !mut && !isVoid(t) {
		r := c.temp(c.u.Ref(t))
		c.assign(mir.L(r), &mir.Ref{Place: mt.root})
		keep = append(keep, r)
	}
	// While the guard runs, bindings are the matched parts themselves.
	for _, b := range mt.binds[i] {
		switch b.pat.Mode {
		case hir.BindRef, hir.BindRefMut:
			id := mt.declare(b)
			mt.bind(id, b)
			if b.pat.Mode == hir.BindRefMut {
				keep = append(keep, id)
			}
		default:
			c.locals[b.pat.Local] = b.place
		}
	}
	pass, fail := c.f.NewBlock(), c.f.NewBlock()
	c.conds++
	c.branch(g, pass, fail, 0)
	c.conds--
	for _, b := range []*mir.Block{pass, fail} {
		for _, id := range keep {
			b.Stmts = append(b.Stmts, &mir.Keep{Local: id})
		}
	}
	c.b = pass
	c.goTo(mt.arms[i])
	c.b = fail
	mt.tree(rest)
}

// split finds the test on the same place as key.
func split(r row, key string) (hir.Pat, []test) {
	for i, t := range r.tests {
		if t.key == key {
			return t.pat, append(append([]test(nil), r.tests[:i]...), r.tests[i+1:]...)
		}
	}
	return nil, r.tests
}

func (mt *matcher) variants(t test, first *hir.VariantPat, rows []row) {
	c := mt.c
	et := c.f.PlaceType(t.place)
	var order []int
	seen := map[int]bool{}
	for _, r := range rows {
		if p, _ := split(r, t.key); p != nil {
			if v := p.(*hir.VariantPat).Variant; !seen[v] {
				seen[v] = true
				order = append(order, v)
			}
		}
	}
	tag := c.temp(c.intT())
	c.assign(mir.L(tag), &mir.Discr{Place: t.place})
	to := make([]*mir.Block, len(order))
	for i := range to {
		to[i] = c.f.NewBlock()
	}
	var other *mir.Block
	if len(order) < len(et.Named.Variants) {
		other = c.f.NewBlock()
	}
	if cold := mt.coldVariant(t.key, rows); cold >= 0 && len(et.Named.Variants) == 2 {
		// A branch rather than a switch, to say which side is rare.
		at := func(v int) *mir.Block {
			if i := slices.Index(order, v); i >= 0 {
				return to[i]
			}
			return other
		}
		is := c.temp(c.boolT())
		c.assign(mir.L(is), &mir.Binary{Op: "==", X: use(tag, c.intT()), Y: c.intConst(int64(cold))})
		c.term(&mir.If{Cond: use(is, c.boolT()), Then: at(cold), Else: at(1 - cold), Likely: 2})
	} else {
		sw := &mir.Switch{X: use(tag, c.intT()), To: slices.Clone(to), Default: other}
		for _, v := range order {
			sw.Vals = append(sw.Vals, int64(v))
		}
		c.term(sw)
	}
	for i, v := range order {
		var sub []row
		for _, r := range rows {
			p, others := split(r, t.key)
			switch {
			case p == nil:
				sub = append(sub, r)
			case p.(*hir.VariantPat).Variant == v:
				args := p.(*hir.VariantPat).Args
				alts := [][]test{others}
				for n, a := range args {
					if n >= len(et.Named.Variants[v].Types) {
						break
					}
					var next [][]test
					for _, have := range alts {
						for _, more := range c.expand(c.part(t.place, et, v, n), a) {
							next = append(next, append(append([]test(nil), have...), more...))
						}
					}
					alts = next
				}
				for _, a := range alts {
					sub = append(sub, row{r.arm, a})
				}
			}
		}
		c.b = to[i]
		mt.tree(sub)
	}
	if other != nil {
		c.b = other
		mt.tree(without(rows, t.key))
	}
}

// coldVariant is the variant that only rarely taken arms test for, or -1.
func (mt *matcher) coldVariant(key string, rows []row) int {
	for _, r := range rows {
		if p, _ := split(r, key); p != nil && mt.m.Arms[r.arm].Cold {
			return p.(*hir.VariantPat).Variant
		}
	}
	return -1
}

// without keeps the rows that don't test the place.
func without(rows []row, key string) []row {
	var out []row
	for _, r := range rows {
		if p, _ := split(r, key); p == nil {
			out = append(out, r)
		}
	}
	return out
}

// matching keeps the rows that can still match when the place equals v.
func matching(rows []row, key string, v any) []row {
	var out []row
	for _, r := range rows {
		p, others := split(r, key)
		if p == nil {
			out = append(out, r)
		} else if p.(*hir.ConstPat).Value.V == v {
			out = append(out, row{r.arm, others})
		}
	}
	return out
}

// differing keeps the rows that can still match when the place is not v.
func differing(rows []row, key string, v any) []row {
	var out []row
	for _, r := range rows {
		if p, _ := split(r, key); p == nil || p.(*hir.ConstPat).Value.V != v {
			out = append(out, r)
		}
	}
	return out
}

func (mt *matcher) constant(t test, first *hir.ConstPat, rows []row) {
	c := mt.c
	pt := c.f.PlaceType(t.place)
	val := mir.Operand{Kind: mir.OpCopy, Place: t.place, Type: pt}
	switch {
	case pt.IsInt():
		var vals []any
		seen := map[any]bool{}
		for _, r := range rows {
			if p, _ := split(r, t.key); p != nil {
				if v := p.(*hir.ConstPat).Value.V; !seen[v] {
					seen[v] = true
					vals = append(vals, v)
				}
			}
		}
		sw := &mir.Switch{X: val, Default: c.f.NewBlock()}
		for _, v := range vals {
			n, ok := v.(int64)
			if u, isU := v.(uint64); isU {
				n, ok = int64(u), true
			}
			if !ok {
				panic("lower: integer pattern without an integer")
			}
			sw.Vals = append(sw.Vals, n)
			sw.To = append(sw.To, c.f.NewBlock())
		}
		c.term(sw)
		for i, v := range vals {
			c.b = sw.To[i]
			mt.tree(matching(rows, t.key, v))
		}
		c.b = sw.Default
		mt.tree(without(rows, t.key))
		return
	}
	v := first.Value.V
	cond := val
	if pt != c.boolT() {
		b := c.temp(c.boolT())
		switch {
		case first.Eq != nil: // strings
			f := c.declare(first.Eq)
			st := f.Locals[1].Type
			var x mir.Operand
			if pt == st {
				x = val
			} else {
				r := c.temp(st)
				c.assign(mir.L(r), &mir.Ref{Place: t.place})
				x = use(r, st)
			}
			k := constant(f.Locals[2].Type, v)
			c.emit(&mir.Call{Sym: f.Sym, Args: []mir.Operand{x, k}, Dst: mir.L(b), Pos: c.pos})
		default:
			c.assign(mir.L(b), &mir.Binary{Op: "==", X: val, Y: constant(pt, v)})
		}
		cond = use(b, c.boolT())
	}
	yes, no := c.f.NewBlock(), c.f.NewBlock()
	c.term(&mir.If{Cond: cond, Then: yes, Else: no})
	if pt == c.boolT() {
		c.b = yes
		mt.tree(matching(rows, t.key, true))
		c.b = no
		mt.tree(matching(rows, t.key, false))
		return
	}
	c.b = yes
	mt.tree(matching(rows, t.key, v))
	c.b = no
	mt.tree(differing(rows, t.key, v))
}

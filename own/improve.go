package own

import (
	"strings"

	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// Improve removes copies that a more careful author would not have written:
//
//   - view: a copy (string(bytes), []byte(s), x.clone()) that is only read
//     becomes a borrow of the original;
//   - take: x.clone() where x isn't used again becomes a move of x;
//   - spread: s += a + b, with the sum built only for this, becomes an append
//     of a and one of b;
//   - lend: the parts that strings.Split and Fields return, if they are only
//     read, become views of the string (pieces.go).
//
// Each rewrite is first tried and then handed to the checks every program goes
// through: it stays only if the changed function passes the move and borrow
// checks. So the original is known not to change, move or die while the borrow
// that replaces the copy is in use, by the same argument that makes the user's
// own borrows safe. Library code is left alone, because it may also change
// memory through raw pointers, which those checks don't follow. So are types
// with a clone or drop method, whose calls the program could observe.
//
// A borrow says that the program doesn't change what it points to, which isn't
// enough for a file mapped into memory: writing the file changes the bytes under
// a shared borrow. A function can't tell where its []byte comes from, so a
// program that maps files keeps all its copies of text and bytes.
//
// It must run on a checked program before Elaborate.
func Improve(p *mir.Program) {
	var ch *changers
	maps := p.BySym["rt_mmap_ro"] != nil
	for _, f := range p.Funcs {
		if f.Extern || len(f.Blocks) == 0 || strings.HasPrefix(f.Pos.File, "std/") {
			continue
		}
		for round := 0; round < 3; round++ {
			im := &improver{p: p, f: f, maps: maps}
			edits := im.find()
			if len(edits) == 0 {
				break
			}
			if ch == nil {
				ch = findChangers(p)
			}
			if !im.try(edits, ch.of[f]) {
				break
			}
		}
	}
}

type improver struct {
	p    *mir.Program
	f    *mir.Func
	maps bool // the program maps files into memory
	// per local
	defs   []int
	def    []site // the last definition
	reads  []int  // uses other than shared borrows, Drop and StorageDead
	refs   []int  // shared borrows
	pinned []bool // moved, mutably borrowed, written in part, or held by name
}

type site struct {
	b *mir.Block
	i int
}

func (s site) stmt() mir.Stmt { return s.b.Stmts[s.i] }

// edit changes the function. It may only replace whole statement lists and
// terminators, never change what they point to. An edit does nothing if an
// earlier one has replaced a statement it was made for; the next round finds it
// again.
type edit func()

const maxEdits = 64 // per function; each may cost a run of the checks

func (im *improver) try(edits []edit, changes []bool) bool {
	f := im.f
	save := func() func() {
		stmts, terms := make([][]mir.Stmt, len(f.Blocks)), make([]mir.Term, len(f.Blocks))
		for i, b := range f.Blocks {
			stmts[i], terms[i] = b.Stmts, b.Term
		}
		n := len(f.Locals)
		return func() {
			for i, b := range f.Blocks {
				b.Stmts, b.Term = stmts[i], terms[i]
			}
			f.Locals = f.Locals[:n]
		}
	}
	ok := func() bool {
		if changes != nil && len(changes) < len(f.Locals) {
			changes = append(changes[:len(changes):len(changes)], make([]bool, len(f.Locals)-len(changes))...)
		}
		g := flow.NewGraph(f)
		c := &checker{p: im.p, f: f, g: g, d: discard(), seen: map[string]bool{}, changes: changes}
		m := newMoves(f, g)
		m.solve()
		c.checkMoves(m)
		c.checkBorrows()
		return len(c.d.Diags) == 0
	}
	undo := save()
	for _, e := range edits {
		e()
	}
	if ok() {
		return true
	}
	undo()
	if len(edits) == 1 {
		return false
	}
	any := false
	for i, e := range edits {
		if i == maxEdits {
			break
		}
		undo := save()
		e()
		if ok() {
			any = true
		} else {
			undo()
		}
	}
	return any
}

func (im *improver) find() []edit {
	f := im.f
	n := len(f.Locals)
	im.defs, im.reads, im.refs = make([]int, n), make([]int, n), make([]int, n)
	im.def, im.pinned = make([]site, n), make([]bool, n)
	var edits []edit
	interesting := false
	for _, b := range f.Blocks {
		for i, s := range b.Stmts {
			switch s := s.(type) {
			case *mir.Call:
				interesting = interesting || im.copies(s) || pieces[s.Sym].worker != "" || strings.HasPrefix(s.Sym, "__str_concat")
			case *mir.Keep:
				im.pinned[s.Local] = true
			case *mir.Forget:
				im.pinned[s.Local] = true
			case *mir.Hold:
				im.pinned[s.Holder] = true
				for _, a := range s.Args {
					if a.Kind != mir.OpConst {
						im.pinned[a.Place.Local] = true
					}
				}
			}
			flow.Stmt(s, func(p mir.Place, a flow.Acc, _ *mir.Operand) { im.use(p, a, site{b, i}) })
		}
		flow.Term(b.Term, func(p mir.Place, a flow.Acc, _ *mir.Operand) { im.use(p, a, site{b, len(b.Stmts)}) })
	}
	if !interesting {
		return nil
	}
	for _, b := range f.Blocks {
		for i, s := range b.Stmts {
			c, ok := s.(*mir.Call)
			if !ok || len(c.Dst.Proj) > 0 || int(c.Dst.Local) <= f.NParams {
				continue
			}
			var e edit
			if im.copies(c) {
				if e = im.view(c); e == nil {
					e = im.take(c, site{b, i})
				}
			} else if strings.HasPrefix(c.Sym, "__str_concat") {
				e = im.spread(c, site{b, i})
			} else {
				e = im.lend(c)
			}
			if e != nil {
				edits = append(edits, e)
			}
		}
	}
	return edits
}

func (im *improver) use(p mir.Place, a flow.Acc, at site) {
	l := p.Local
	switch {
	case a == flow.Write && len(p.Proj) == 0:
		im.defs[l]++
		im.def[l] = at
	case a == flow.Read:
		im.reads[l]++
	case a == flow.Borrow:
		im.refs[l]++
	case a == flow.Dead, a == flow.Drop && len(p.Proj) == 0:
	default:
		im.pinned[l] = true
	}
}

// copies reports a call that makes an owned copy of the one thing it borrows.
func (im *improver) copies(c *mir.Call) bool {
	if len(c.Args) != 1 {
		return false
	}
	t := im.f.PlaceType(c.Dst)
	switch {
	case c.Sym == "__str_from_bytes" || c.Sym == "__bytes_from_str":
		return true
	case strings.HasPrefix(c.Sym, "clone$"):
		a := c.Args[0].Type
		return a != nil && a.Kind == types.Ref && !a.Mut && a.Elem == t && im.inert(t, nil)
	}
	return false
}

// inert reports a type whose clone and drop run no code of the program's.
func (im *improver) inert(t *types.Type, seen []*types.Type) bool {
	for _, s := range seen {
		if s == t {
			return true
		}
	}
	seen = append(seen, t)
	switch t.Kind {
	case types.Func, types.Ref, types.RawPtr:
		return false
	case types.List, types.Array, types.Box:
		return im.inert(t.Elem, seen)
	case types.Tuple:
		for _, e := range t.Elems {
			if !im.inert(e, seen) {
				return false
			}
		}
	}
	if t.Named == nil {
		return true
	}
	if t.Named.Iface || t.Named.DropFn != "" || im.p.BySym[t.String()+".clone"] != nil {
		return false
	}
	for _, x := range t.Named.Fields {
		if !im.inert(x.Type, seen) {
			return false
		}
	}
	for _, v := range t.Named.Variants {
		for _, x := range v.Types {
			if !im.inert(x, seen) {
				return false
			}
		}
	}
	return true
}

// view lets the result of c be a borrow.
func (im *improver) view(c *mir.Call) edit {
	f, t := im.f, c.Dst.Local
	if im.defs[t] != 1 || im.pinned[t] {
		return nil
	}
	if d := f.Locals[t].Type; im.maps && (d.Kind == types.String || d.Kind == types.List && d.Elem.Kind == types.Uint8) {
		return nil
	}
	return func() {
		if !im.has(c) {
			return
		}
		vt := im.p.U.Ref(f.Locals[t].Type)
		v := f.NewLocal(f.Locals[t].Name, vt, c.Pos)
		deref := mir.Proj{Kind: mir.ProjDeref, Type: vt.Elem}
		place := func(p mir.Place) mir.Place { return rebase(p, t, v, deref) }
		im.each(func(s mir.Stmt) []mir.Stmt {
			switch s := s.(type) {
			case *mir.Call:
				if s == c {
					var x mir.Rvalue = &mir.Use{X: c.Args[0]}
					if c.Args[0].Type != vt {
						x = &mir.Cast{X: c.Args[0], To: vt}
					}
					return []mir.Stmt{&mir.Assign{Dst: mir.L(v), X: x, Pos: c.Pos}}
				}
			case *mir.Drop:
				if s.Place.Local == t {
					return nil
				}
			case *mir.StorageDead:
				if s.Local == t {
					return []mir.Stmt{&mir.StorageDead{Local: v, Pos: s.Pos}}
				}
			}
			if !mentions(s, t) {
				return []mir.Stmt{s}
			}
			return []mir.Stmt{mapStmt(s, place)}
		})
		im.eachTerm(place)
	}
}

// take moves the original instead of cloning it.
func (im *improver) take(c *mir.Call, at site) edit {
	a := c.Args[0]
	if a.Kind == mir.OpConst || len(a.Place.Proj) > 0 || a.Type.Elem != im.f.PlaceType(c.Dst) {
		return nil
	}
	r := a.Place.Local
	d := im.def[r]
	if im.defs[r] != 1 || im.reads[r] != 1 || im.refs[r] != 0 || im.pinned[r] || d.b != at.b || d.i >= at.i {
		return nil
	}
	as, ok := d.stmt().(*mir.Assign)
	if !ok {
		return nil
	}
	ref, ok := as.X.(*mir.Ref)
	if !ok || ref.Mut || len(ref.Place.Proj) > 0 {
		return nil
	}
	x := ref.Place.Local
	if im.f.Locals[x].Type != a.Type.Elem || im.unowned(x) {
		return nil
	}
	return func() {
		if !im.has(as, c) {
			return
		}
		im.each(func(s mir.Stmt) []mir.Stmt {
			switch s {
			case mir.Stmt(as):
				return nil
			case mir.Stmt(c):
				return []mir.Stmt{&mir.Assign{Dst: c.Dst, Pos: c.Pos,
					X: &mir.Use{X: mir.Operand{Kind: mir.OpMove, Place: mir.L(x), Type: a.Type.Elem}}}}
			}
			return []mir.Stmt{s}
		})
	}
}

// unowned reports a local that may be the header of somebody else's storage: a
// mutable window, a list over raw memory or a list of views.
func (im *improver) unowned(x mir.LocalID) bool {
	for _, b := range im.f.Blocks {
		for _, s := range b.Stmts {
			if a, ok := s.(*mir.Assign); ok && a.Dst.Local == x {
				if in, ok := a.X.(*mir.Intrinsic); ok && windowHeader(in) {
					return true
				}
			}
			if c, ok := s.(*mir.Call); ok && c.Dst.Local == x && lends(c) {
				return true
			}
		}
	}
	return false
}

// spread turns t = a + b; s.append(&t) into s.append(a); s.append(b).
func (im *improver) spread(c *mir.Call, at site) edit {
	f, t := im.f, c.Dst.Local
	if im.defs[t] != 1 || im.pinned[t] || im.refs[t] != 1 || im.reads[t] != 0 {
		return nil
	}
	// The one borrow of t, and the append that is its only use.
	for i := at.i + 1; i < len(at.b.Stmts); i++ {
		ra, ok := at.b.Stmts[i].(*mir.Assign)
		if !ok {
			continue
		}
		ref, ok := ra.X.(*mir.Ref)
		if !ok || ref.Place.Local != t {
			continue
		}
		r := ra.Dst.Local
		if len(ref.Place.Proj) > 0 || len(ra.Dst.Proj) > 0 || im.defs[r] != 1 || im.reads[r] != 1 || im.refs[r] != 0 || im.pinned[r] {
			return nil
		}
		for j := i + 1; j < len(at.b.Stmts); j++ {
			ap, ok := at.b.Stmts[j].(*mir.Call)
			if !ok || ap.Sym != "string.append" || len(ap.Args) != 2 {
				continue
			}
			if a := ap.Args[1]; a.Kind == mir.OpConst || a.Place.Local != r || len(a.Place.Proj) > 0 {
				continue
			}
			w := ap.Args[0]
			if w.Kind != mir.OpMove || len(w.Place.Proj) > 0 || im.defs[w.Place.Local] != 1 {
				return nil
			}
			wd := im.def[w.Place.Local]
			if wd.b != at.b || wd.i <= at.i || wd.i >= j {
				return nil
			}
			wa, ok := wd.stmt().(*mir.Assign)
			if !ok {
				return nil
			}
			target, ok := wa.X.(*mir.Ref)
			if !ok || !target.Mut {
				return nil
			}
			return func() {
				if !im.has(c, ra, wa, ap) {
					return
				}
				var keep, appends []mir.Stmt
				for _, a := range c.Args {
					if a.Kind != mir.OpConst {
						p := f.NewLocal("", a.Type, c.Pos)
						keep = append(keep, &mir.Assign{Dst: mir.L(p), Pos: c.Pos, X: &mir.Use{X: a}})
						a = mir.Operand{Kind: mir.OpCopy, Place: mir.L(p), Type: a.Type}
					}
					m := f.NewLocal("", w.Type, ap.Pos)
					appends = append(appends,
						&mir.Assign{Dst: mir.L(m), Pos: wa.Pos, X: &mir.Ref{Place: target.Place, Mut: true}},
						&mir.Call{Dst: ap.Dst, Sym: ap.Sym, Pos: ap.Pos,
							Args: []mir.Operand{{Kind: mir.OpMove, Place: mir.L(m), Type: w.Type}, a}})
				}
				im.each(func(s mir.Stmt) []mir.Stmt {
					switch s {
					case mir.Stmt(c):
						return keep
					case mir.Stmt(ap):
						return appends
					case mir.Stmt(ra), mir.Stmt(wa):
						return nil
					}
					switch s := s.(type) {
					case *mir.Drop:
						if s.Place.Local == t {
							return nil
						}
					case *mir.StorageDead:
						if s.Local == t {
							return nil
						}
					}
					return []mir.Stmt{s}
				})
			}
		}
		return nil
	}
	return nil
}

// each rebuilds the statement list of every block.
func (im *improver) each(g func(mir.Stmt) []mir.Stmt) {
	for _, b := range im.f.Blocks {
		out := make([]mir.Stmt, 0, len(b.Stmts))
		for _, s := range b.Stmts {
			out = append(out, g(s)...)
		}
		b.Stmts = out
	}
}

// has reports whether all these statements are still in the function.
func (im *improver) has(want ...mir.Stmt) bool {
	n := 0
	for _, b := range im.f.Blocks {
		for _, s := range b.Stmts {
			for _, w := range want {
				if s == w {
					n++
				}
			}
		}
	}
	return n == len(want)
}

func (im *improver) eachTerm(m func(mir.Place) mir.Place) {
	op := func(o mir.Operand) mir.Operand {
		if o.Kind != mir.OpConst {
			o.Place = m(o.Place)
		}
		return o
	}
	for _, b := range im.f.Blocks {
		switch t := b.Term.(type) {
		case *mir.If:
			n := *t
			n.Cond = op(t.Cond)
			b.Term = &n
		case *mir.Switch:
			n := *t
			n.X = op(t.X)
			b.Term = &n
		case *mir.Panic:
			n := *t
			n.Msg = op(t.Msg)
			b.Term = &n
		}
	}
}

// rebase replaces local t at the root of p, and in its indices, by *v.
func rebase(p mir.Place, t, v mir.LocalID, deref mir.Proj) mir.Place {
	changed := p.Local == t
	for _, j := range p.Proj {
		if j.Kind == mir.ProjIndex && j.Idx.Kind != mir.OpConst {
			changed = true
		}
	}
	if !changed {
		return p
	}
	q := mir.Place{Local: p.Local}
	if p.Local == t {
		q = mir.Place{Local: v, Proj: []mir.Proj{deref}}
	}
	for _, j := range p.Proj {
		if j.Kind == mir.ProjIndex && j.Idx.Kind != mir.OpConst {
			j.Idx.Place = rebase(j.Idx.Place, t, v, deref)
		}
		q.Proj = append(q.Proj, j)
	}
	return q
}

func mentions(s mir.Stmt, l mir.LocalID) bool {
	found := false
	flow.Stmt(s, func(p mir.Place, _ flow.Acc, _ *mir.Operand) { found = found || p.Local == l })
	return found
}

// mapStmt returns s with every place it reads or writes mapped. It copies what
// it changes, so that the old statement can be put back.
func mapStmt(s mir.Stmt, m func(mir.Place) mir.Place) mir.Stmt {
	op := func(o mir.Operand) mir.Operand {
		if o.Kind != mir.OpConst {
			o.Place = m(o.Place)
		}
		return o
	}
	ops := func(xs []mir.Operand) []mir.Operand {
		out := make([]mir.Operand, len(xs))
		for i, x := range xs {
			out[i] = op(x)
		}
		return out
	}
	switch s := s.(type) {
	case *mir.Assign:
		n := &mir.Assign{Dst: m(s.Dst), Pos: s.Pos, X: s.X}
		switch r := s.X.(type) {
		case *mir.Use:
			n.X = &mir.Use{X: op(r.X)}
		case *mir.Unary:
			n.X = &mir.Unary{Op: r.Op, X: op(r.X)}
		case *mir.Binary:
			n.X = &mir.Binary{Op: r.Op, X: op(r.X), Y: op(r.Y)}
		case *mir.Cast:
			n.X = &mir.Cast{X: op(r.X), To: r.To}
		case *mir.Ref:
			n.X = &mir.Ref{Place: m(r.Place), Mut: r.Mut}
		case *mir.Window:
			n.X = &mir.Window{Place: m(r.Place), Lo: op(r.Lo), Hi: op(r.Hi), Mut: r.Mut}
		case *mir.Aggregate:
			n.X = &mir.Aggregate{Type: r.Type, V: r.V, Elems: ops(r.Elems)}
		case *mir.Discr:
			n.X = &mir.Discr{Place: m(r.Place)}
		case *mir.Len:
			n.X = &mir.Len{Place: m(r.Place)}
		case *mir.FuncVal:
			c := *r
			c.Env = op(r.Env)
			n.X = &c
		case *mir.Intrinsic:
			n.X = &mir.Intrinsic{Op: r.Op, TArgs: r.TArgs, Args: ops(r.Args), Type: r.Type}
		}
		return n
	case *mir.Call:
		c := &mir.Call{Dst: m(s.Dst), Sym: s.Sym, Args: ops(s.Args), Pos: s.Pos}
		if s.Ptr != nil {
			p := op(*s.Ptr)
			c.Ptr = &p
		}
		return c
	case *mir.Drop:
		return &mir.Drop{Place: m(s.Place), Pos: s.Pos}
	case *mir.BoundsCheck:
		return &mir.BoundsCheck{Idx: op(s.Idx), Len: op(s.Len), Slice: s.Slice, Pos: s.Pos}
	case *mir.NonZero:
		return &mir.NonZero{X: op(s.X), Pos: s.Pos}
	}
	return s
}

package own

import (
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

// Elaborate removes each Drop that has nothing to do, and puts a bool flag test
// around each one that depends on the path taken. The Drops that remain are
// unconditional; codegen turns them into calls to the type's drop glue.
func Elaborate(p *mir.Program) {
	for _, f := range p.Funcs {
		if f.Extern || len(f.Blocks) == 0 {
			continue
		}
		elaborate(p.U, f)
	}
}

type dropKind int

const (
	dropAlways dropKind = iota
	dropNever
	dropMaybe
)

func elaborate(u *types.Universe, f *mir.Func) {
	g := flow.NewGraph(f)
	m := newMoves(f, g)
	m.solve()

	kind := map[*mir.Drop]dropKind{}
	flagged := make([]bool, len(f.Locals))
	var order []mir.LocalID
	for _, b := range g.Order {
		s := m.in[b].clone()
		for _, st := range b.Stmts {
			if d, ok := st.(*mir.Drop); ok {
				l := int(d.Place.Local)
				switch {
				case !f.PlaceType(d.Place).NeedsDrop():
					kind[d] = dropNever
				case len(d.Place.Proj) > 0:
					// A part that may have been moved out is skipped: a leak is
					// safe, a second free is not.
					for i := m.n; i < len(m.paths); i++ {
						if s.uninit.Has(i) && isPrefix(m.paths[i], d.Place) {
							kind[d] = dropNever
						}
					}
				case !s.init.Has(l):
					kind[d] = dropNever
				case s.uninit.Has(l):
					kind[d] = dropMaybe
					if !flagged[l] {
						flagged[l] = true
						order = append(order, d.Place.Local)
					}
				}
			}
			m.stmt(s, st)
		}
	}

	flags := make([]mir.LocalID, len(f.Locals))
	boolT := u.Basic(types.Bool)
	set := func(l mir.LocalID, v bool) mir.Stmt {
		return &mir.Assign{Dst: mir.L(flags[l]), Pos: f.Locals[l].Pos,
			X: &mir.Use{X: mir.Operand{Kind: mir.OpConst, Type: boolT, Const: v}}}
	}
	var entry []mir.Stmt
	for _, l := range order {
		flags[l] = f.NewLocal("", boolT, f.Locals[l].Pos)
		entry = append(entry, set(l, l >= 1 && int(l) <= f.NParams))
	}

	// Each block is rebuilt; a flagged drop splits it.
	for _, b := range g.Order {
		stmts, term := b.Stmts, b.Term
		cur := b
		var out []mir.Stmt
		for _, st := range stmts {
			// after holds the flag updates this statement causes.
			var off, on []mir.LocalID
			note := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
				l := p.Local
				if len(p.Proj) > 0 || int(l) >= len(flagged) || !flagged[l] {
					return
				}
				switch a {
				case flow.Move, flow.Dead, flow.Drop:
					off = append(off, l)
				case flow.Write:
					on = append(on, l)
				}
			}
			if fg, ok := st.(*mir.Forget); ok {
				note(mir.L(fg.Local), flow.Dead, nil)
			} else {
				flow.Stmt(st, note)
			}
			if d, ok := st.(*mir.Drop); ok {
				switch kind[d] {
				case dropNever:
					continue
				case dropMaybe:
					yes, rest := f.NewBlock(), f.NewBlock()
					yes.Stmts, yes.Term = []mir.Stmt{d}, &mir.Goto{To: rest}
					cur.Stmts = out
					cur.Term = &mir.If{Cond: mir.Operand{Kind: mir.OpCopy, Place: mir.L(flags[d.Place.Local]), Type: boolT}, Then: yes, Else: rest}
					cur, out = rest, nil
				default:
					out = append(out, d)
				}
			} else {
				out = append(out, st)
			}
			for _, l := range off {
				out = append(out, set(l, false))
			}
			for _, l := range on {
				out = append(out, set(l, true))
			}
		}
		cur.Stmts, cur.Term = out, term
	}
	f.Blocks[0].Stmts = append(entry, f.Blocks[0].Stmts...)
}

package own

import (
	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

// strings.Split and Fields return a list of copies. Where the program only
// reads them, the parts can stay where they are: the call gets the flag that
// makes them views, strings with cap 0 that point into the string that was cut
// up. The list is then itself like a borrow of that string, although its type
// doesn't say so. The borrow checks know (lends), and make sure of two things:
//
//   - the list and everything borrowed from it carries the loan of the string,
//     so the string can't change, move or die before their last use;
//   - nothing takes an element, or the list, away. A string moved out of the
//     list has a type without borrows, and the loan would be forgotten.
//     Lending the list mutably would allow that too.
//
// Whoever gets at a part by a shared borrow can't tell it from an owned one: a
// string literal also has cap 0, and so has the header made for a window.
// Dropping such a list frees the list only, and doesn't look at the text.

// pieces are the functions that can lend: the number of arguments of the
// worker, whose last argument is the flag.
var pieces = map[string]struct {
	worker string
	args   int
}{
	"strings.Split":  {"strings.__split", 4},
	"strings.SplitN": {"strings.__split", 4},
	"strings.Fields": {"strings.__fields", 2},
}

// lends reports a call whose result borrows from its first argument although
// its type holds no borrow.
func lends(c *mir.Call) bool {
	if c.Sym != "strings.__split" && c.Sym != "strings.__fields" || len(c.Args) == 0 {
		return false
	}
	flag := c.Args[len(c.Args)-1]
	return flag.Kind == mir.OpConst && flag.Const == true
}

// lend makes the parts that c returns views.
func (im *improver) lend(c *mir.Call) edit {
	to, ok := pieces[c.Sym]
	t := c.Dst.Local
	if !ok || im.defs[t] != 1 || im.pinned[t] || im.p.BySym[to.worker] == nil {
		return nil
	}
	return func() {
		if !im.has(c) {
			return
		}
		n := &mir.Call{Dst: c.Dst, Sym: to.worker, Pos: c.Pos, Args: append([]mir.Operand(nil), c.Args...)}
		constant := func(k types.Kind, v any) {
			n.Args = append(n.Args, mir.Operand{Kind: mir.OpConst, Type: im.p.U.Basic(k), Const: v})
		}
		if c.Sym == "strings.Split" {
			constant(types.Int64, int64(-1))
		}
		constant(types.Bool, true)
		if len(n.Args) != to.args {
			panic("own: " + to.worker + " has other parameters than expected")
		}
		im.each(func(s mir.Stmt) []mir.Stmt {
			if s == mir.Stmt(c) {
				return []mir.Stmt{n}
			}
			return []mir.Stmt{s}
		})
	}
}

// checkLent reports anything that could take a part out of a list of views.
// The program can't cause this: only Improve makes such lists, and gives the
// change up when this complains.
func (b *borrows) checkLent() {
	lent := map[mir.LocalID]bool{}
	for _, bl := range b.f.Blocks {
		for _, s := range bl.Stmts {
			if c, ok := s.(*mir.Call); ok && lends(c) {
				lent[c.Dst.Local] = true
				if len(c.Dst.Proj) > 0 || int(c.Dst.Local) <= b.f.NParams {
					b.report(c.Pos, "a list of views must stay in a variable", "")
				}
			}
		}
	}
	if len(lent) == 0 {
		return
	}
	var pos ast.Pos
	see := func(p mir.Place, a flow.Acc, o *mir.Operand) {
		if !lent[p.Local] {
			return
		}
		switch a {
		case flow.Borrow, flow.Dead:
			return
		case flow.Drop, flow.Write:
			if len(p.Proj) == 0 {
				return
			}
		case flow.Read:
			if o == nil || !b.f.PlaceType(p).NeedsDrop() {
				return // its length, or part of the text
			}
		}
		b.report(pos, "a list of views can only be read", "")
	}
	for _, bl := range b.f.Blocks {
		for _, s := range bl.Stmts {
			pos = flow.Pos(s)
			flow.Stmt(s, see)
			switch s := s.(type) {
			case *mir.Forget:
				see(mir.L(s.Local), flow.Move, nil)
			case *mir.Keep:
				see(mir.L(s.Local), flow.Move, nil)
			case *mir.Hold:
				see(mir.L(s.Holder), flow.Move, nil)
				for _, o := range s.Args {
					if o.Kind != mir.OpConst {
						see(o.Place, flow.Move, nil)
					}
				}
			}
		}
		flow.Term(bl.Term, see)
	}
}

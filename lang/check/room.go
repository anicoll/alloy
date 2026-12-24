package check

import (
	"reflect"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/types"
)

// Room for the appends of a counted loop. In
//
//	for _, x := range xs { out = append(out, f(x)) }
//
// out is given room for len(xs) more elements before the loop. Only appends
// that every round makes count, and only in a loop that nothing leaves early,
// so the loop fills the room it was given unless it panics. A number to count
// to may be anything, so there the room is limited to maxRoom elements: a loop
// that would have panicked or exited early must not run out of memory first.
// The room shows in cap(out) alone, which the language leaves open.

const maxRoom = 1 << 16

type roomFor struct {
	v    *ast.Ident // the list, where the first append names it
	each int64      // appends per round
}

// rooms finds the lists that body appends to once or more in every round and
// doesn't mention otherwise. bound is what the loop counts to.
func (f *fn) rooms(body *ast.Block, bound ast.Expr) []roomFor {
	var found []roomFor
	for _, s := range body.Stmts {
		id := appended(s)
		if id == nil {
			continue
		}
		known := false
		for i := range found {
			if found[i].v.Name == id.Name {
				found[i].each++
				known = true
			}
		}
		if !known && f.ownList(id.Name) {
			found = append(found, roomFor{id, 1})
		}
	}
	if found == nil || f.hasVar("append") {
		return nil
	}
	names := map[string]int64{}
	if !namesIn(reflect.ValueOf(body), names) {
		return nil
	}
	inBound := map[string]int64{}
	namesIn(reflect.ValueOf(bound), inBound)
	keep := found[:0]
	for _, r := range found {
		if names[r.v.Name] == 2*r.each && inBound[r.v.Name] == 0 {
			keep = append(keep, r)
		}
	}
	return keep
}

// appended returns x if s is x = append(x, v).
func appended(s ast.Stmt) *ast.Ident {
	a, ok := s.(*ast.AssignStmt)
	if !ok || a.Op != "=" || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return nil
	}
	to, ok := a.Lhs[0].(*ast.Ident)
	if !ok {
		return nil
	}
	call, ok := a.Rhs[0].(*ast.Call)
	if !ok || call.Spread || len(call.Args) != 2 {
		return nil
	}
	fun, ok := call.Fun.(*ast.Ident)
	from, ok2 := call.Args[0].(*ast.Ident)
	if !ok || !ok2 || fun.Name != "append" || from.Name != to.Name {
		return nil
	}
	return from
}

// ownList reports whether name is a list variable of this very function. A
// parameter may be a window, which must panic at its first append, not here.
func (f *fn) ownList(name string) bool {
	for s := f.scope; s != nil; s = s.up {
		if v, ok := s.vars[name]; ok {
			return v.t != nil && v.t.Kind == types.List && v.owned && !v.byRef && v.param < 0 && v.ro == ""
		}
	}
	return false
}

var stringType = reflect.TypeOf("")

// namesIn counts every string in a piece of syntax, whatever it stands for. It
// returns false at a statement that may leave the loop.
func namesIn(v reflect.Value, names map[string]int64) bool {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return true
		}
		switch v.Interface().(type) {
		case *ast.ReturnStmt, *ast.BranchStmt, *ast.Try:
			return false
		}
		return namesIn(v.Elem(), names)
	case reflect.Slice:
		for i := range v.Len() {
			if !namesIn(v.Index(i), names) {
				return false
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if !namesIn(v.Field(i), names) {
				return false
			}
		}
	case reflect.String:
		if v.Type() == stringType {
			names[v.String()]++
		}
	}
	return true
}

// makeRoom reserves for the appends of a loop of n rounds; most limits n.
func (f *fn) makeRoom(rooms []roomFor, n *opd, most int64) {
	for _, r := range rooms {
		pos := r.v.Pos // where the append itself would be refused
		f.emitOK(pos, f.preludeCall(pos, "__room", f.expr(r.v, nil), n, f.intOpd(r.each, pos), f.intOpd(most, pos)))
	}
}

// countRoom does the same for `for i := 0; i < n; i++`.
func (f *fn) countRoom(s *ast.ForStmt) {
	cond, ok := s.Cond.(*ast.Binary)
	init, ok2 := s.Init.(*ast.VarStmt)
	post, ok3 := s.Post.(*ast.IncDecStmt)
	if !ok || !ok2 || !ok3 || cond.Op != "<" || !post.Inc || len(init.Names) != 1 || len(init.Values) != 1 {
		return
	}
	i, ok := cond.X.(*ast.Ident)
	j, ok2 := post.X.(*ast.Ident)
	zero, ok3 := init.Values[0].(*ast.BasicLit)
	if !ok || !ok2 || !ok3 || i.Name != init.Names[0] || j.Name != i.Name || zero.Text != "0" {
		return
	}
	n := cond.Y
	if call, ok := n.(*ast.Call); ok {
		fun, ok := call.Fun.(*ast.Ident)
		if !ok || fun.Name != "len" || len(call.Args) != 1 || f.hasVar("len") {
			return
		}
		n = call.Args[0]
	}
	switch n := n.(type) {
	case *ast.BasicLit:
	case *ast.Ident:
		if !f.hasVar(n.Name) {
			return
		}
	default:
		return
	}
	rooms := f.rooms(s.Body, cond.Y)
	if len(rooms) == 0 {
		return
	}
	c := f.c
	before := len(c.d.Diags)
	o := f.expr(cond.Y, c.tInt)
	if o.isBad(c) || o.t != c.tInt {
		c.dropFnDiags(before) // the condition itself will say so
		return
	}
	f.makeRoom(rooms, o, maxRoom)
}

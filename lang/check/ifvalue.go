package check

import "github.com/anicoll/alloy/lang/ast"

// ifValue turns the if at the end of a block that has a value into a match on
// its condition or pattern. It is nil if the if can't have a value itself:
// without an else, or with a branch that ends in another kind of statement.
func ifValue(s *ast.IfStmt) ast.Expr {
	if s.Init != nil || !endsInValue(s.Then) {
		return nil
	}
	var other *ast.Block
	switch e := s.Else.(type) {
	case *ast.Block:
		if !endsInValue(e) {
			return nil
		}
		other = e
	case *ast.IfStmt:
		if ifValue(e) == nil {
			return nil
		}
		other = &ast.Block{Pos: e.Pos, Stmts: []ast.Stmt{e}}
	default:
		return nil
	}
	m := &ast.Match{Pos: s.Pos, X: s.X}
	pat := s.Pat
	if pat == nil {
		m.X = s.Cond
		pat = &ast.LitPat{Pos: s.Pos, X: &ast.Ident{Pos: s.Pos, Name: "true"}}
	}
	m.Arms = []*ast.Arm{
		{Pos: s.Pos, Pat: pat, Body: &ast.BlockExpr{Pos: s.Then.Pos, Block: s.Then}},
		{Pos: s.Pos, Pat: &ast.WildPat{Pos: s.Pos}, Body: &ast.BlockExpr{Pos: other.Pos, Block: other}},
	}
	return m
}

func endsInValue(b *ast.Block) bool {
	if len(b.Stmts) == 0 {
		return false
	}
	switch s := b.Stmts[len(b.Stmts)-1].(type) {
	case *ast.ExprStmt, *ast.ReturnStmt, *ast.BranchStmt:
		return true
	case *ast.IfStmt:
		return ifValue(s) != nil
	}
	return false
}

// valueless finds the arm that has no value where others have one.
func (f *fn) valueless(m *ast.Match, vals []*opd) *ast.Pos {
	var at *ast.Pos
	some := false
	for i, v := range vals {
		switch {
		case v.t == nil || v.t.Kind != f.c.tVoid.Kind && v.t.Kind != f.c.tNever.Kind:
			some = true
		case v.t.Kind == f.c.tVoid.Kind && at == nil:
			p := m.Arms[i].Body.Position()
			if v.noValue != nil {
				p = *v.noValue
			} else if b, ok := m.Arms[i].Body.(*ast.BlockExpr); ok && len(b.Block.Stmts) > 0 {
				p = b.Block.Stmts[len(b.Block.Stmts)-1].Position()
			}
			at = &p
		}
	}
	if !some {
		return nil
	}
	return at
}

const armNoValue = "this arm ends without a value, but the match is used as one"

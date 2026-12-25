package parser

import (
	"strconv"
	"strings"

	"github.com/anicoll/alloy/lang/ast"
)

// Print writes f as canonical source. For a file that parsed without errors the
// output parses back to the same tree, positions aside.
func Print(f *ast.File) string {
	p := &printer{}
	p.ws("package ", f.Package, "\n")
	for _, im := range f.Imports {
		p.ws("\nimport ")
		if im.Name != "" {
			p.ws(im.Name, " ")
		}
		p.ws(strconv.Quote(im.Path), "\n")
	}
	for i := 0; i < len(f.Decls); i++ {
		p.ws("\n")
		switch d := f.Decls[i].(type) {
		case *ast.FuncDecl:
			p.funcDecl(d)
		case *ast.TypeDecl:
			p.ws("type ")
			p.typeDecl(d)
		case *ast.ConstDecl:
			group := []*ast.ConstDecl{d}
			for i+1 < len(f.Decls) {
				n, ok := f.Decls[i+1].(*ast.ConstDecl)
				if !ok || n.Iota == 0 {
					break
				}
				group = append(group, n)
				i++
			}
			p.consts(group)
		}
		p.ws("\n")
	}
	return p.b.String()
}

func (p *printer) typeDecl(d *ast.TypeDecl) {
	p.ws(d.Name)
	p.typeParams(d.TypeParams)
	p.ws(" ")
	if d.Alias {
		p.ws("= ")
	}
	p.typ(d.Type)
}

type printer struct {
	b      strings.Builder
	indent int
}

func (p *printer) ws(s ...string) {
	for _, x := range s {
		p.b.WriteString(x)
	}
}

func (p *printer) nl() {
	p.b.WriteByte('\n')
	// Beyond this depth indentation would make the output quadratic.
	for i := 0; i < min(p.indent, 40); i++ {
		p.b.WriteByte('\t')
	}
}

func sep[T any](p *printer, xs []T, f func(T)) {
	for i, x := range xs {
		if i > 0 {
			p.ws(", ")
		}
		f(x)
	}
}

func (p *printer) consts(group []*ast.ConstDecl) {
	one := func(i int) {
		c := group[i]
		p.ws(c.Name)
		if i > 0 && c.Value == group[i-1].Value && c.Type == group[i-1].Type {
			return
		}
		if c.Type != nil {
			p.ws(" ")
			p.typ(c.Type)
		}
		p.ws(" = ")
		p.expr(c.Value, 0, false)
	}
	p.ws("const ")
	if len(group) == 1 && group[0].Iota == 0 {
		one(0)
		return
	}
	p.ws("(")
	p.indent++
	// Names declared together share an Iota and print on one line.
	for i := 0; i < len(group); {
		j := i + 1
		for j < len(group) && group[j].Iota == group[i].Iota {
			j++
		}
		p.nl()
		if j == i+1 {
			one(i)
		} else {
			sep(p, group[i:j], func(c *ast.ConstDecl) { p.ws(c.Name) })
			if t := group[i].Type; t != nil {
				p.ws(" ")
				p.typ(t)
			}
			p.ws(" = ")
			sep(p, group[i:j], func(c *ast.ConstDecl) { p.expr(c.Value, 0, false) })
		}
		i = j
	}
	p.indent--
	p.nl()
	p.ws(")")
}

func (p *printer) typeParams(tps []ast.TypeParam) {
	if len(tps) == 0 {
		return
	}
	p.ws("[")
	sep(p, tps, func(t ast.TypeParam) {
		p.ws(t.Name, " ")
		p.typ(t.Constraint)
	})
	p.ws("]")
}

func (p *printer) param(a ast.Param) {
	if a.Name != "" {
		p.ws(a.Name, " ")
	}
	switch a.Mode {
	case ast.ModeMut:
		p.ws("mut ")
	case ast.ModeOwn:
		p.ws("own ")
	}
	if a.Variadic {
		p.ws("...")
		p.typ(a.Type.(*ast.ListType).Elem)
		return
	}
	p.typ(a.Type)
}

func (p *printer) signature(params []ast.Param, result ast.TypeExpr) {
	p.ws("(")
	sep(p, params, p.param)
	p.ws(")")
	if result != nil {
		p.ws(" ")
		p.typ(result)
	}
}

func (p *printer) funcDecl(f *ast.FuncDecl) {
	if f.Extern {
		p.ws("extern ")
	}
	p.ws("func ")
	if f.Recv != nil {
		// Prefix type parameters read the same as ones after the name.
		p.typeParams(f.TypeParams)
		if f.TypeParams != nil {
			p.ws(" ")
		}
		p.ws("(")
		p.param(*f.Recv)
		p.ws(") ", f.Name)
	} else {
		p.ws(f.Name)
		p.typeParams(f.TypeParams)
	}
	p.signature(f.Params, f.Result)
	if f.Body != nil {
		p.ws(" ")
		p.block(f.Body)
	}
}

func (p *printer) typ(t ast.TypeExpr) {
	switch t := t.(type) {
	case *ast.NamedType:
		if t.Pkg != "" {
			p.ws(t.Pkg, ".")
		}
		p.ws(t.Name)
		if t.Args != nil {
			p.ws("[")
			sep(p, t.Args, p.typ)
			p.ws("]")
		}
	case *ast.ListType:
		p.ws("[]")
		p.typ(t.Elem)
	case *ast.ArrayType:
		p.ws("[")
		if t.Len == nil {
			p.ws("...")
		} else {
			p.expr(t.Len, 0, false)
		}
		p.ws("]")
		p.typ(t.Elem)
	case *ast.MapType:
		p.ws("map[")
		p.typ(t.Key)
		p.ws("]")
		p.typ(t.Value)
	case *ast.ChanType:
		p.ws("chan ")
		p.typ(t.Elem)
	case *ast.BoxType:
		p.ws("*")
		p.typ(t.Elem)
	case *ast.RefType:
		p.ws("&")
		if t.Mut {
			p.ws("mut ")
		} else if r, ok := t.Elem.(*ast.RefType); ok && !r.Mut {
			p.ws("(")
			p.typ(r)
			p.ws(")")
			return
		}
		p.typ(t.Elem)
	case *ast.TupleType:
		p.ws("(")
		sep(p, t.Elems, p.typ)
		p.ws(")")
	case *ast.FuncType:
		p.ws("func")
		p.signature(t.Params, t.Result)
	case *ast.StructType:
		p.ws("struct ")
		members(p, t.Fields, func(f ast.Field) {
			if !f.Embedded {
				p.ws(f.Name, " ")
			}
			p.typ(f.Type)
			if f.TagText != "" {
				p.ws(" ", f.TagText)
			}
		})
	case *ast.EnumType:
		p.ws("enum ")
		members(p, t.Variants, func(v ast.Variant) {
			p.ws(v.Name)
			if v.Types != nil {
				p.ws("(")
				sep(p, v.Types, p.typ)
				p.ws(")")
			}
		})
	case *ast.InterfaceType:
		p.ws("interface ")
		if len(t.Embeds) > 0 {
			p.ws("{")
			p.indent++
			for _, e := range t.Embeds {
				p.nl()
				p.typ(e)
			}
			for _, m := range t.Methods {
				p.nl()
				if m.Recv != nil {
					p.ws("mut ")
				}
				p.ws(m.Name)
				p.signature(m.Params, m.Result)
			}
			p.indent--
			p.nl()
			p.ws("}")
			return
		}
		members(p, t.Methods, func(m *ast.FuncDecl) {
			if m.Recv != nil {
				p.ws("mut ")
			}
			p.ws(m.Name)
			p.signature(m.Params, m.Result)
		})
	}
}

func members[T any](p *printer, xs []T, f func(T)) {
	p.ws("{")
	p.indent++
	for _, x := range xs {
		p.nl()
		f(x)
	}
	p.indent--
	if len(xs) > 0 {
		p.nl()
	}
	p.ws("}")
}

// ---- statements ----

func (p *printer) block(b *ast.Block) {
	p.ws("{")
	p.stmts(b.Stmts)
	p.nl()
	p.ws("}")
}

func (p *printer) stmts(ss []ast.Stmt) {
	p.indent++
	for _, s := range ss {
		p.nl()
		p.stmt(s, false)
	}
	p.indent--
}

func (p *printer) label(l string) {
	if l != "" {
		p.ws(l, ":")
		p.nl()
	}
}

func (p *printer) exprs(xs []ast.Expr, hdr bool) {
	sep(p, xs, func(x ast.Expr) { p.expr(x, 0, hdr) })
}

// stmt prints s. hdr is set inside an if, for or switch header.
func (p *printer) stmt(s ast.Stmt, hdr bool) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		p.expr(s.X, 0, hdr)
	case *ast.VarStmt:
		if s.Short {
			p.ws(strings.Join(s.Names, ", "), " := ")
			p.exprs(s.Values, hdr)
			return
		}
		p.ws("var ", strings.Join(s.Names, ", "))
		if s.Type != nil {
			p.ws(" ")
			p.typ(s.Type)
		}
		if s.Values != nil {
			p.ws(" = ")
			p.exprs(s.Values, hdr)
		}
	case *ast.ConstStmt:
		if len(s.Decls) == 0 {
			p.ws("const ()")
			return
		}
		p.consts(s.Decls)
	case *ast.LetStmt:
		p.pattern(s.Pat)
		p.ws(" := ")
		p.expr(s.X, 0, hdr)
	case *ast.TypeStmt:
		p.ws("type ")
		if len(s.Decls) == 1 {
			p.typeDecl(s.Decls[0])
			return
		}
		p.ws("(")
		p.indent++
		for _, d := range s.Decls {
			p.nl()
			p.typeDecl(d)
		}
		p.indent--
		p.nl()
		p.ws(")")
	case *ast.FuncStmt:
		p.ws("func ", s.Name)
		p.signature(s.Lit.Type.Params, s.Lit.Type.Result)
		p.ws(" ")
		p.block(s.Lit.Body)
	case *ast.LabeledBlock:
		p.label(s.Label)
		p.block(s.Body)
	case *ast.AssignStmt:
		p.exprs(s.Lhs, hdr)
		p.ws(" ", s.Op, " ")
		p.exprs(s.Rhs, hdr)
	case *ast.IncDecStmt:
		p.expr(s.X, 0, hdr)
		if s.Inc {
			p.ws("++")
		} else {
			p.ws("--")
		}
	case *ast.SendStmt:
		p.expr(s.Chan, 0, hdr)
		p.ws(" <- ")
		p.expr(s.Value, 0, hdr)
	case *ast.Block:
		p.block(s)
	case *ast.IfStmt:
		p.ws("if ")
		if s.Init != nil {
			p.stmt(s.Init, true)
			p.ws("; ")
		}
		if s.Pat != nil {
			p.pattern(s.Pat)
			p.ws(" := ")
			p.expr(s.X, 0, true)
		} else {
			p.expr(s.Cond, 0, true)
		}
		p.ws(" ")
		p.block(s.Then)
		if s.Else != nil {
			p.ws(" else ")
			p.stmt(s.Else, false)
		}
	case *ast.ForStmt:
		p.label(s.Label)
		p.ws("for ")
		switch {
		case s.Pat != nil:
			p.pattern(s.Pat)
			p.ws(" := ")
			p.expr(s.X, 0, true)
			p.ws(" ")
		case s.Init != nil || s.Post != nil:
			if s.Init != nil {
				p.stmt(s.Init, true)
			}
			p.ws("; ")
			if s.Cond != nil {
				p.expr(s.Cond, 0, true)
			}
			p.ws("; ")
			if s.Post != nil {
				p.stmt(s.Post, true)
				p.ws(" ")
			}
		case s.Cond != nil:
			p.expr(s.Cond, 0, true)
			p.ws(" ")
		}
		p.block(s.Body)
	case *ast.RangeStmt:
		p.label(s.Label)
		p.ws("for ")
		name := func(n string, pat ast.Pattern) {
			if pat != nil {
				p.pattern(pat)
			} else {
				p.ws(n)
			}
		}
		if s.Key != "" || s.KeyPat != nil {
			name(s.Key, s.KeyPat)
			if s.Value != "" || s.ValuePat != nil {
				p.ws(", ")
				name(s.Value, s.ValuePat)
			}
			p.ws(" := ")
		}
		p.ws("range ")
		p.expr(s.X, 0, true)
		p.ws(" ")
		p.block(s.Body)
	case *ast.SwitchStmt:
		p.label(s.Label)
		p.ws("switch ")
		if s.Init != nil {
			p.stmt(s.Init, true)
			p.ws("; ")
		}
		if s.Tag != nil {
			p.expr(s.Tag, 0, true)
			p.ws(" ")
		}
		p.ws("{")
		for _, c := range s.Cases {
			p.nl()
			if c.Default {
				p.ws("default:")
			} else {
				p.ws("case ")
				p.exprs(c.Values, false)
				p.ws(":")
			}
			p.stmts(c.Body.Stmts)
		}
		p.nl()
		p.ws("}")
	case *ast.SelectStmt:
		p.label(s.Label)
		p.ws("select {")
		for _, c := range s.Cases {
			p.nl()
			switch {
			case c.Default:
				p.ws("default:")
			case c.Send:
				p.ws("case ")
				p.expr(c.Chan, 0, false)
				p.ws(" <- ")
				p.expr(c.Value, 0, false)
				p.ws(":")
			default:
				p.ws("case ")
				if c.Name != "" {
					p.ws(c.Name, " := ")
				}
				p.ws("<-")
				p.operandOfUnary("<-", c.Chan, false)
				p.ws(":")
			}
			p.stmts(c.Body.Stmts)
		}
		p.nl()
		p.ws("}")
	case *ast.ReturnStmt:
		p.ws("return")
		if s.Values != nil {
			p.ws(" ")
			p.exprs(s.Values, hdr)
		}
	case *ast.BranchStmt:
		p.ws(s.Tok)
		if s.Label != "" {
			p.ws(" ", s.Label)
		}
	case *ast.DeferStmt:
		p.ws("defer ")
		p.expr(s.Call, 0, hdr)
	case *ast.ScopeStmt:
		p.ws("scope ")
		p.block(s.Body)
	}
}

// ---- expressions ----

const (
	precUnary   = 6
	precPostfix = 7
)

func exprPrec(e ast.Expr) int {
	switch e := e.(type) {
	case *ast.Binary:
		return precedence(token{kind: tOp, text: e.Op})
	case *ast.Unary, *ast.Go:
		return precUnary
	case *ast.FuncLit:
		if e.Expr != nil { // it takes everything that follows
			return 0
		}
	}
	return precPostfix + 1
}

func (p *printer) operandOfUnary(op string, x ast.Expr, hdr bool) {
	min := precUnary
	// "- -x" must not print as "--x".
	if u, ok := x.(*ast.Unary); ok && (u.Op[0] == op[len(op)-1] || op == "&" && u.Op == "^") {
		min = precPostfix
	}
	p.expr(x, min, hdr)
}

// postfixOperand prints the x of x.f, x(..), x[..] and x?.
func (p *printer) postfixOperand(x ast.Expr, hdr bool) {
	paren := false
	switch x := x.(type) {
	case *ast.BasicLit:
		paren = x.Kind == ast.IntLit || x.Kind == ast.FloatLit
	case *ast.TypeExprE:
		// "func()(x)" would read x as the result type.
		switch x.Type.(type) {
		case *ast.NamedType, *ast.StructType:
		case *ast.ListType, *ast.ArrayType, *ast.MapType, *ast.ChanType:
			sub := &printer{}
			sub.typ(x.Type)
			s := sub.b.String()
			paren = strings.Contains(s, "func") || strings.Contains(s, "&")
		default:
			paren = true
		}
	}
	if paren {
		p.ws("(")
		p.expr(x, 0, false)
		p.ws(")")
		return
	}
	p.expr(x, precPostfix, hdr)
}

// expr prints e, in parentheses if it binds looser than min. hdr is set where a
// "{" after a name would end an if, for, switch or match header.
func (p *printer) expr(e ast.Expr, min int, hdr bool) {
	paren := exprPrec(e) < min
	if hdr {
		switch e := e.(type) {
		case *ast.CompositeLit:
			_, named := e.Type.(*ast.NamedType)
			paren = paren || named
		case *ast.TypeExprE:
			paren = true
		}
	}
	if paren {
		p.ws("(")
		hdr = false
		defer p.ws(")")
	}
	switch e := e.(type) {
	case *ast.Ident:
		p.ws(e.Name)
	case *ast.BasicLit:
		p.ws(e.Text)
	case *ast.CompositeLit:
		if e.Type != nil {
			p.typ(e.Type)
		}
		p.ws("{")
		sep(p, e.Elems, func(kv ast.KeyedElem) {
			if kv.Key != nil {
				p.expr(kv.Key, 0, false)
				p.ws(": ")
			}
			p.expr(kv.Value, 0, false)
		})
		p.ws("}")
	case *ast.FuncLit:
		if e.Own {
			p.ws("own ")
		}
		if e.Expr != nil {
			p.ws("func(")
			sep(p, e.Type.Params, func(a ast.Param) {
				if a.Type == nil {
					p.ws(a.Name)
				} else {
					p.param(a)
				}
			})
			p.ws(") => ")
			p.expr(e.Expr, 0, hdr)
			return
		}
		p.typ(e.Type)
		p.ws(" ")
		p.block(e.Body)
	case *ast.Selector:
		p.postfixOperand(e.X, hdr)
		p.ws(".", e.Name)
	case *ast.Index:
		p.postfixOperand(e.X, hdr)
		p.ws("[")
		p.exprs(e.Args, false)
		p.ws("]")
	case *ast.Slice:
		p.postfixOperand(e.X, hdr)
		p.ws("[")
		if e.Lo != nil {
			p.expr(e.Lo, 0, false)
		}
		p.ws(":")
		if e.Hi != nil {
			p.expr(e.Hi, 0, false)
		}
		p.ws("]")
	case *ast.Call:
		p.postfixOperand(e.Fun, hdr)
		p.ws("(")
		p.exprs(e.Args, false)
		if e.Spread {
			if n := len(e.Args); n > 0 {
				if l, ok := e.Args[n-1].(*ast.BasicLit); ok && (l.Kind == ast.IntLit || l.Kind == ast.FloatLit) {
					p.ws(" ")
				}
			}
			p.ws("...")
		}
		p.ws(")")
	case *ast.Try:
		p.postfixOperand(e.X, hdr)
		p.ws("?")
	case *ast.Unary:
		p.ws(e.Op)
		p.operandOfUnary(e.Op, e.X, hdr)
	case *ast.Binary:
		prec := exprPrec(e)
		p.expr(e.X, prec, hdr)
		p.ws(" ", e.Op, " ")
		p.expr(e.Y, prec+1, hdr)
	case *ast.Tuple:
		p.ws("(")
		p.exprs(e.Elems, false)
		p.ws(")")
	case *ast.Go:
		p.ws("go ")
		p.expr(e.Call, precPostfix, hdr)
	case *ast.Match:
		p.ws("match ")
		p.expr(e.X, 0, true)
		p.ws(" {")
		p.indent++
		for _, a := range e.Arms {
			p.nl()
			p.pattern(a.Pat)
			if a.Guard != nil {
				p.ws(" if ")
				p.expr(a.Guard, 0, false)
			}
			p.ws(" => ")
			p.expr(a.Body, 0, false)
		}
		p.indent--
		p.nl()
		p.ws("}")
	case *ast.TypeExprE:
		p.typ(e.Type)
	case *ast.BlockExpr:
		p.block(e.Block)
	case *ast.StmtExpr:
		p.stmt(e.Stmt, false)
	}
}

// ---- patterns ----

func (p *printer) pattern(x ast.Pattern) {
	switch x := x.(type) {
	case *ast.WildPat:
		p.ws("_")
	case *ast.BindPat:
		p.ws(x.Name)
	case *ast.LitPat:
		p.expr(x.X, 0, false)
	case *ast.VariantPat:
		if x.Enum != nil {
			p.typ(x.Enum)
			p.ws(".")
		}
		p.ws(x.Name)
		if x.Args != nil || x.Enum == nil {
			p.ws("(")
			sep(p, x.Args, p.pattern)
			p.ws(")")
		}
	case *ast.TypePat:
		p.pattern(x.Bind)
		p.ws(" ")
		p.typ(x.Type)
	case *ast.StructPat:
		p.typ(x.Type)
		p.ws("{")
		sep(p, x.Fields, func(f ast.FieldPat) {
			if f.Name != "" {
				p.ws(f.Name, ": ")
			}
			p.pattern(f.Pat)
		})
		if x.Rest {
			if len(x.Fields) > 0 {
				p.ws(", ")
			}
			p.ws("..")
		}
		p.ws("}")
	case *ast.TuplePat:
		p.ws("(")
		sep(p, x.Elems, p.pattern)
		p.ws(")")
	case *ast.OrPat:
		for i, a := range x.Alts {
			if i > 0 {
				p.ws(" | ")
			}
			p.pattern(a)
		}
	}
}

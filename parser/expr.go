package parser

import "github.com/anicoll/alloy/ast"

func precedence(t token) int {
	if t.kind != tOp {
		return 0
	}
	switch t.text {
	case "||":
		return 1
	case "&&":
		return 2
	case "==", "!=", "<", "<=", ">", ">=":
		return 3
	case "+", "-", "|", "^":
		return 4
	case "*", "/", "%", "<<", ">>", "&", "&^":
		return 5
	}
	return 0
}

func (p *parser) expr() ast.Expr { return p.binary(1) }

// header parses with "T{" not read as a composite literal.
func (p *parser) header() ast.Expr {
	old := p.noLit
	p.noLit = true
	x := p.expr()
	p.noLit = old
	return x
}

func (p *parser) exprList() []ast.Expr {
	out := []ast.Expr{p.expr()}
	for p.at(",") && !(p.inArm && (p.peek(1).is("}") || p.armFollows())) {
		p.next()
		out = append(out, p.expr())
	}
	return out
}

// armFollows reports whether the "," here is followed by another match arm.
func (p *parser) armFollows() bool {
	n := 0
	for j := p.i + 1; j < len(p.toks); j++ {
		switch t := p.toks[j]; {
		case t.is("(") || t.is("[") || t.is("{"):
			n++
		case t.is(")") || t.is("]") || t.is("}"):
			if n--; n < 0 {
				return false
			}
		case n == 0 && t.is("=>"):
			return true
		case n == 0 && t.is(";"), t.kind == tEOF:
			return false
		}
	}
	return false
}

func (p *parser) binary(min int) ast.Expr {
	x := p.unary()
	// Each operator deepens the tree, so it counts towards the nesting limit.
	n := 0
	for {
		prec := precedence(p.tok())
		if prec < min || n > maxDepth*4 {
			if n > maxDepth*4 {
				p.errorf(p.pos(), "expression is too long")
				p.i = len(p.toks) - 1
			}
			return x
		}
		pos := p.pos()
		op := p.next().text
		x = &ast.Binary{Pos: pos, Op: op, X: x, Y: p.binary(prec + 1)}
		n++
	}
}

func (p *parser) bad(pos ast.Pos) ast.Expr { return &ast.Ident{Pos: pos, Name: "_"} }

func (p *parser) unary() ast.Expr {
	pos := p.pos()
	if !p.enter() {
		return p.bad(pos)
	}
	defer p.leave()
	t := p.tok()
	if t.kind != tOp {
		return p.primary()
	}
	switch t.text {
	case "-", "+", "!", "^", "<-", "*":
		p.mark(p.i, roleUnary)
		p.next()
		return &ast.Unary{Pos: pos, Op: t.text, X: p.unary()}
	case "&":
		if p.peek(1).is("mut") {
			return p.postfix(&ast.TypeExprE{Pos: pos, Type: p.typ()})
		}
		p.mark(p.i, roleUnary)
		p.next()
		return &ast.Unary{Pos: pos, Op: "&", X: p.unary()}
	case "go":
		p.next()
		x := p.unary()
		c, ok := x.(*ast.Call)
		if !ok {
			p.errorf(pos, "go needs a function call")
			return x
		}
		return &ast.Go{Pos: pos, Call: c}
	}
	return p.primary()
}

func (p *parser) primary() ast.Expr { return p.postfix(p.operand()) }

func (p *parser) operand() ast.Expr {
	pos := p.pos()
	t := p.tok()
	switch t.kind {
	case tIdent:
		p.next()
		return &ast.Ident{Pos: pos, Name: t.text}
	case tInt, tFloat:
		p.next()
		k := ast.IntLit
		if t.kind == tFloat {
			k = ast.FloatLit
		}
		return &ast.BasicLit{Pos: pos, Kind: k, Text: t.text}
	case tString:
		p.next()
		return &ast.BasicLit{Pos: pos, Kind: ast.StringLit, Text: t.text, Str: t.str}
	case tRune:
		p.next()
		return &ast.BasicLit{Pos: pos, Kind: ast.RuneLit, Text: t.text, Rune: t.r}
	case tOp:
		switch t.text {
		case "(":
			p.next()
			var elems []ast.Expr
			p.list(")", func() { elems = append(elems, p.expr()) })
			if len(elems) == 1 {
				return elems[0]
			}
			return &ast.Tuple{Pos: pos, Elems: elems}
		case "[", "map", "chan", "struct":
			typ := p.typ()
			if p.at("{") {
				return p.compositeLit(pos, typ)
			}
			return &ast.TypeExprE{Pos: pos, Type: typ}
		case "func":
			return p.funcLit(pos, false)
		case "own":
			p.next()
			if !p.at("func") {
				p.expected("\"func\" after own")
				return p.bad(pos)
			}
			return p.funcLit(pos, true)
		case "match":
			return p.match()
		}
	}
	p.expected("expression")
	if t.text == "if" {
		p.help(pos, "if has no value here; write match cond { true => a, false => b }")
	}
	// Leave closers and newlines for the caller to resynchronise on.
	switch t.text {
	case ";", ")", "]", "}", "{", ",", "":
	default:
		p.next()
	}
	return p.bad(pos)
}

func (p *parser) funcLit(pos ast.Pos, own bool) ast.Expr {
	tpos := p.pos()
	p.next() // func
	ft := &ast.FuncType{Pos: tpos, Params: p.params()}
	ft.Result = p.result()
	if p.got("=>") {
		if ft.Result != nil {
			p.errorf(ft.Result.Position(), "func(..) => expr has no result type")
		}
		for i := range ft.Params { // bare names, not types
			a := &ft.Params[i]
			if n, ok := a.Type.(*ast.NamedType); ok && a.Name == "" && n.Pkg == "" && n.Args == nil && a.Mode == ast.ModeBorrow && !a.Variadic {
				a.Name, a.Type = n.Name, nil
			} else if a.Name == "" {
				p.errorf(a.Pos, "this parameter needs a name")
			}
		}
		old := p.inArm
		p.inArm = false
		x := p.expr()
		p.inArm = old
		return &ast.FuncLit{Pos: pos, Own: own, Type: ft, Expr: x}
	}
	if !p.at("{") {
		if own {
			p.expected("function body")
		}
		return &ast.TypeExprE{Pos: pos, Type: ft}
	}
	old := p.noLit
	p.noLit = false
	b := p.block()
	p.noLit = old
	return &ast.FuncLit{Pos: pos, Own: own, Type: ft, Body: b}
}

func isTypeName(x ast.Expr) bool {
	switch x := x.(type) {
	case *ast.Ident:
		return true
	case *ast.Selector:
		_, ok := x.X.(*ast.Ident)
		return ok
	case *ast.Index:
		if _, ok := x.X.(*ast.Index); ok {
			return false
		}
		return isTypeName(x.X)
	}
	return false
}

// toType reinterprets an expression as a type, or returns nil.
func toType(x ast.Expr) ast.TypeExpr {
	switch x := x.(type) {
	case *ast.Ident:
		return &ast.NamedType{Pos: x.Pos, Name: x.Name}
	case *ast.Selector:
		if id, ok := x.X.(*ast.Ident); ok {
			return &ast.NamedType{Pos: id.Pos, Pkg: id.Name, Name: x.Name}
		}
	case *ast.Index:
		n, ok := toType(x.X).(*ast.NamedType)
		if !ok || n.Args != nil {
			return nil
		}
		for _, a := range x.Args {
			t := toType(a)
			if t == nil {
				return nil
			}
			n.Args = append(n.Args, t)
		}
		return n
	case *ast.TypeExprE:
		return x.Type
	case *ast.Unary:
		if t := toType(x.X); t != nil {
			switch x.Op {
			case "*":
				return &ast.BoxType{Pos: x.Pos, Elem: t}
			case "&":
				return &ast.RefType{Pos: x.Pos, Elem: t}
			}
		}
	case *ast.Tuple:
		tt := &ast.TupleType{Pos: x.Pos}
		for _, e := range x.Elems {
			t := toType(e)
			if t == nil {
				return nil
			}
			tt.Elems = append(tt.Elems, t)
		}
		return tt
	}
	return nil
}

func (p *parser) postfix(x ast.Expr) ast.Expr {
	for n := 0; ; n++ {
		if n > maxDepth*4 {
			p.errorf(p.pos(), "expression is too long")
			p.i = len(p.toks) - 1
			return x
		}
		pos := p.pos()
		t := p.tok()
		if t.kind != tOp {
			return x
		}
		switch t.text {
		case ".":
			p.next()
			if p.tok().kind == tInt {
				x = &ast.Selector{Pos: pos, X: x, Name: p.next().text}
			} else if p.at("(") {
				p.next()
				if p.at("type") {
					p.errorf(pos, "there is no switch on x.(type); write match x { v T => .. _ => .. }")
				} else {
					p.errorf(pos, "there are no type assertions; write if v T := x { .. } or match x { v T => .. }")
				}
				p.skipPast(")")
			} else {
				x = &ast.Selector{Pos: pos, X: x, Name: p.member("name after \".\"")}
			}
		case "?":
			p.next()
			x = &ast.Try{Pos: pos, X: x}
		case "(":
			p.mark(p.i, roleAttach)
			p.next()
			c := &ast.Call{Pos: pos, Fun: x}
			p.list(")", func() {
				if c.Spread {
					p.errorf(p.pos(), "\"...\" must follow the last argument")
				}
				c.Args = append(c.Args, p.expr())
				if p.at("...") {
					p.mark(p.i, rolePostfix)
				}
				if p.got("...") {
					c.Spread = true
				}
			})
			x = c
		case "[":
			x = p.index(x, pos)
		case "{":
			// A written-out type ([]T, map[K]V) was handled by operand, so only
			// names and parenthesised types get here.
			if _, ok := x.(*ast.TypeExprE); p.noLit || !ok && !isTypeName(x) {
				return x
			}
			typ := toType(x)
			if typ == nil {
				return x
			}
			x = p.compositeLit(x.Position(), typ)
		default:
			return x
		}
	}
}

func (p *parser) index(x ast.Expr, pos ast.Pos) ast.Expr {
	p.mark(p.i, roleAttach)
	p.next() // [
	old := p.noLit
	p.noLit = false
	defer func() { p.noLit = old }()
	var lo ast.Expr
	if !p.at(":") {
		if p.at("]") {
			p.expected("index expression")
			p.next()
			return x
		}
		lo = p.expr()
	}
	if p.at(":") {
		p.mark(p.i, roleSlice)
	}
	if p.got(":") {
		s := &ast.Slice{Pos: pos, X: x, Lo: lo}
		if !p.at("]") {
			s.Hi = p.expr()
		}
		if p.at(":") {
			p.errorf(p.pos(), "there are no slices with a capacity, xs[a:b:c]; a window can't grow anyway")
			p.next()
			p.expr()
		}
		if !p.expect("]") {
			p.skipPast("]")
		}
		return s
	}
	ix := &ast.Index{Pos: pos, X: x, Args: []ast.Expr{lo}}
	if p.got(",") {
		p.list("]", func() { ix.Args = append(ix.Args, p.expr()) })
	} else if !p.expect("]") {
		p.skipPast("]")
	}
	return ix
}

func (p *parser) compositeLit(pos ast.Pos, typ ast.TypeExpr) ast.Expr {
	c := &ast.CompositeLit{Pos: pos, Type: typ}
	if !p.enter() {
		return c
	}
	defer p.leave()
	p.mark(p.i, roleLit)
	p.expect("{")
	elem := func() ast.Expr {
		if p.at("{") {
			return p.compositeLit(p.pos(), nil)
		}
		return p.expr()
	}
	p.list("}", func() {
		kv := ast.KeyedElem{Value: elem()}
		if p.got(":") {
			kv.Key, kv.Value = kv.Value, elem()
		}
		c.Elems = append(c.Elems, kv)
	})
	if p.i > 0 && p.toks[p.i-1].is("}") {
		p.mark(p.i-1, roleLit)
	}
	return c
}

func (p *parser) match() ast.Expr {
	m := &ast.Match{Pos: p.pos()}
	p.next() // match
	call := p.at("(")
	m.X = p.header()
	old := p.noLit
	p.noLit = false
	defer func() { p.noLit = old }()
	if !p.at("{") && call {
		p.expected("\"{\"")
		p.help(p.pos(), "match is a keyword, not a function: match x { pattern => value }")
		return m
	}
	if !p.expect("{") {
		return m
	}
	for !p.at("}") && !p.eof() {
		if p.got(";") || p.got(",") {
			continue
		}
		start, n := p.i, p.nerr
		a := &ast.Arm{Pos: p.pos(), Pat: p.pattern()}
		if p.got("if") {
			a.Guard = p.expr()
		}
		if p.expect("=>") {
			a.Body = p.armBody()
			m.Arms = append(m.Arms, a)
		}
		if !p.at("}") && !p.got(";") && !p.got(",") {
			if p.nerr == n {
				p.expected("newline, \",\" or \"}\" after match arm")
			}
			p.syncStmt()
		}
		if p.i == start {
			p.next()
		}
	}
	p.expect("}")
	return m
}

func (p *parser) armBody() ast.Expr {
	pos := p.pos()
	if p.at("{") {
		return &ast.BlockExpr{Pos: pos, Block: p.block()}
	}
	old := p.inArm
	p.inArm = true
	defer func() { p.inArm = old }()
	t := p.tok()
	if t.kind == tOp {
		switch t.text {
		case "return", "break", "continue", "if", "for", "switch", "select", "scope", "defer", "var", "const":
			ss := p.stmt()
			if len(ss) != 1 {
				p.errorf(pos, "wrap this match arm in braces")
				return p.bad(pos)
			}
			return &ast.StmtExpr{Pos: pos, Stmt: ss[0]}
		}
	}
	s := p.simple(false)
	if es, ok := s.(*ast.ExprStmt); ok {
		return es.X
	}
	return &ast.StmtExpr{Pos: pos, Stmt: s}
}

// ---- patterns ----

func (p *parser) pattern() ast.Pattern {
	pos := p.pos()
	first := p.onePattern()
	if !p.at("|") {
		return first
	}
	or := &ast.OrPat{Pos: pos}
	add := func(x ast.Pattern) {
		if o, ok := x.(*ast.OrPat); ok {
			or.Alts = append(or.Alts, o.Alts...)
		} else {
			or.Alts = append(or.Alts, x)
		}
	}
	add(first)
	for p.at("|") {
		p.mark(p.i, rolePattern)
		p.next()
		add(p.onePattern())
	}
	return or
}

func (p *parser) onePattern() ast.Pattern {
	pos := p.pos()
	bad := &ast.WildPat{Pos: pos}
	if !p.enter() {
		return bad
	}
	defer p.leave()
	t := p.tok()
	switch t.kind {
	case tInt, tFloat, tString, tRune:
		return &ast.LitPat{Pos: pos, X: p.operand()}
	case tIdent:
		if u := p.peek(1); u.kind == tIdent || u.is("*") || u.is("map") || u.is("chan") || u.is("struct") && !p.peek(2).is("{") || u.is("[") && p.namedParam() {
			p.next()
			x := &ast.TypePat{Pos: pos, Bind: bad}
			if t.text != "_" {
				x.Bind = &ast.BindPat{Pos: pos, Name: t.text}
			}
			// "s struct" asks for any struct.
			if st := p.tok(); st.is("struct") && !p.peek(1).is("{") {
				x.Type = &ast.NamedType{Pos: p.pos(), Name: "struct"}
				p.next()
				return x
			}
			x.Type = p.typ()
			return x
		}
		if t.text == "_" {
			p.next()
			return bad
		}
		return p.namePattern()
	}
	switch {
	case t.is("-"):
		p.mark(p.i, roleUnary)
		p.next()
		if k := p.tok().kind; k != tInt && k != tFloat && k != tIdent {
			p.expected("number after \"-\"")
			return bad
		}
		return &ast.LitPat{Pos: pos, X: &ast.Unary{Pos: pos, Op: "-", X: p.operand()}}
	case t.is("("):
		p.next()
		var elems []ast.Pattern
		p.list(")", func() { elems = append(elems, p.pattern()) })
		if len(elems) == 1 {
			return elems[0]
		}
		return &ast.TuplePat{Pos: pos, Elems: elems}
	}
	p.expected("pattern")
	switch t.text {
	case ";", ")", "]", "}", "=>", "":
	default:
		p.next()
	}
	return bad
}

// namePattern parses name, Variant(..), Enum.Variant and pkg.Enum.Variant(..).
func (p *parser) namePattern() ast.Pattern {
	pos := p.pos()
	name := p.next().text
	var enum *ast.NamedType
	var args []ast.TypeExpr
	if p.at("[") {
		p.mark(p.i, roleAttach)
		p.next()
		p.list("]", func() { args = append(args, p.typ()) })
		if !p.at(".") && !p.at("{") {
			p.expected("\".\" after type arguments")
		}
	}
	for p.got(".") {
		switch {
		case enum == nil:
			enum = &ast.NamedType{Pos: pos, Name: name, Args: args}
		case enum.Pkg == "" && enum.Args == nil:
			enum.Pkg, enum.Name, enum.Args = enum.Name, name, args
		default:
			p.errorf(pos, "too many names in pattern")
		}
		args = nil
		name = p.ident("variant name")
		if p.at("[") && enum.Pkg == "" {
			p.mark(p.i, roleAttach)
			p.next()
			p.list("]", func() { args = append(args, p.typ()) })
		}
	}
	if p.at("{") {
		t := &ast.NamedType{Pos: pos, Name: name, Args: args}
		if enum != nil {
			t.Pkg = enum.Name
			if enum.Pkg != "" || enum.Args != nil {
				p.errorf(pos, "too many names in pattern")
			}
		}
		return p.structPattern(pos, t)
	}
	v := &ast.VariantPat{Pos: pos, Name: name}
	if enum != nil {
		v.Enum = enum
	}
	p.mark(p.i, roleAttach)
	if p.got("(") {
		p.list(")", func() { v.Args = append(v.Args, p.pattern()) })
		return v
	}
	if enum != nil {
		return v
	}
	if name == "true" || name == "false" {
		return &ast.LitPat{Pos: pos, X: &ast.Ident{Pos: pos, Name: name}}
	}
	return &ast.BindPat{Pos: pos, Name: name}
}

// structPattern parses {Name: pattern, ..} or {pattern, pattern}.
func (p *parser) structPattern(pos ast.Pos, t ast.TypeExpr) ast.Pattern {
	x := &ast.StructPat{Pos: pos, Type: t}
	p.next() // {
	p.list("}", func() {
		if p.at("..") {
			if x.Rest {
				p.errorf(p.pos(), "\"..\" can be written only once")
			}
			p.next()
			x.Rest = true
			return
		}
		f := ast.FieldPat{Pos: p.pos()}
		if x.Rest {
			p.errorf(f.Pos, "\"..\" must come last")
		}
		if p.tok().kind == tIdent && p.peek(1).is(":") {
			f.Name = p.next().text
			p.next()
		}
		f.Pat = p.pattern()
		x.Fields = append(x.Fields, f)
	})
	return x
}

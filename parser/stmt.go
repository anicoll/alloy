package parser

import "github.com/anicoll/alloy/ast"

// block parses "{ statements }".
func (p *parser) block() *ast.Block {
	b := &ast.Block{Pos: p.pos()}
	if !p.expect("{") {
		b.End = b.Pos
		return b
	}
	old, arm := p.noLit, p.inArm
	p.noLit, p.inArm = false, false
	b.Stmts = p.stmts()
	for p.at("case") || p.at("default") {
		p.errorf(p.pos(), "%s outside switch or select", p.tok().text)
		p.next()
		p.syncStmt()
		b.Stmts = append(b.Stmts, p.stmts()...)
	}
	p.noLit, p.inArm = old, arm
	b.End = p.pos()
	p.expect("}")
	return b
}

// atTopFunc spots a function declaration inside a block: a "}" is missing. A
// type may be declared there, whatever column it starts in.
func (p *parser) atTopFunc() bool {
	t := p.tok()
	return t.col == 1 && (t.is("func") && p.peek(1).kind == tIdent || t.is("extern"))
}

func (p *parser) stmts() []ast.Stmt {
	var out []ast.Stmt
	for !p.eof() && !p.at("}") && !p.at("case") && !p.at("default") && !p.atTopFunc() {
		if p.got(";") {
			continue
		}
		start, n := p.i, p.nerr
		out = append(out, p.stmt()...)
		if !p.at("}") && !p.at("case") && !p.at("default") && !p.got(";") && !p.eof() {
			if p.nerr == n {
				p.expected("newline or \"}\" after statement")
			}
			p.syncStmt()
		}
		if p.i == start {
			p.next()
		}
	}
	return out
}

// syncStmt skips to just after the next ";" at this nesting level, or to the
// "}" that closes it.
func (p *parser) syncStmt() {
	for n := 0; !p.eof(); p.next() {
		t := p.tok()
		switch {
		case t.is("{") || t.is("(") || t.is("["):
			n++
		case t.is(")") || t.is("]"):
			n--
		case t.is("}"):
			if n <= 0 {
				return
			}
			n--
		case t.is(";") && n <= 0:
			p.next()
			return
		case p.atTopFunc():
			return
		}
	}
}

// stmt parses one statement; a var group gives several.
func (p *parser) stmt() []ast.Stmt {
	pos := p.pos()
	if !p.enter() {
		return nil
	}
	defer p.leave()
	one := func(s ast.Stmt) []ast.Stmt { return []ast.Stmt{s} }
	t := p.tok()
	if t.kind == tIdent && p.peek(1).is(":") {
		p.next()
		p.next()
		for p.got(";") {
		}
		switch {
		case p.at("for"):
			return one(p.forStmt(p.pos(), t.text))
		case p.at("switch"):
			return one(p.switchStmt(t.text))
		case p.at("select"):
			return one(p.selectStmt(t.text))
		case p.at("{"):
			return one(&ast.LabeledBlock{Pos: pos, Label: t.text, Body: p.block()})
		}
		p.errorf(pos, "a label must be on a for, switch, select or block")
		return nil
	}
	// Words that are not Alloy's, followed by what only they could be.
	if n := p.peek(1); t.kind == tIdent && (n.kind == tIdent || n.kind == tInt || n.is("!")) {
		switch t.text {
		case "while":
			p.errorf(pos, "there is no while")
			p.help(pos, "write for condition { .. }")
			return one(p.forStmt(pos, ""))
		case "goto":
			p.errorf(pos, "there is no goto")
			p.help(pos, "use a loop, or break and continue with a label")
			p.next()
			p.next()
			return nil
		}
	}
	if t.kind == tIdent && (t.text == "fallthrough" && p.peek(1).is(";")) {
		p.errorf(pos, "there is no %s", t.text)
		p.next()
		p.syncStmt()
		return nil
	}
	if p.atDestructuring() {
		s := &ast.LetStmt{Pos: pos, Pat: p.pattern()}
		switch s.Pat.(type) {
		case *ast.StructPat, *ast.TuplePat:
		default:
			p.errorf(pos, "the left side of \":=\" is names, a struct pattern or a tuple pattern")
		}
		p.expect(":=")
		s.X = p.expr()
		return one(s)
	}
	if t.kind != tOp {
		return one(p.simple(false))
	}
	switch t.text {
	case "var":
		p.next()
		var out []ast.Stmt
		p.group(func(int) { out = append(out, p.varSpec()) })
		return out
	case "const":
		return one(&ast.ConstStmt{Pos: pos, Decls: p.constDecls()})
	case "type":
		p.next()
		s := &ast.TypeStmt{Pos: pos}
		p.group(func(int) { s.Decls = append(s.Decls, p.typeSpec()) })
		return one(s)
	case "func":
		if p.peek(1).kind == tIdent {
			return one(p.funcStmt())
		}
	case "{":
		return one(p.block())
	case "if":
		return one(p.ifStmt())
	case "for":
		return one(p.forStmt(pos, ""))
	case "switch":
		return one(p.switchStmt(""))
	case "select":
		return one(p.selectStmt(""))
	case "scope":
		p.next()
		return one(&ast.ScopeStmt{Pos: pos, Body: p.block()})
	case "return":
		p.next()
		r := &ast.ReturnStmt{Pos: pos}
		if !p.at(";") && !p.at("}") && !p.at(",") && !p.at("case") && !p.at("default") && !p.eof() {
			r.Values = p.exprList()
		}
		return one(r)
	case "break", "continue":
		p.next()
		b := &ast.BranchStmt{Pos: pos, Tok: t.text}
		if p.tok().kind == tIdent {
			b.Label = p.next().text
		}
		return one(b)
	case "defer":
		p.next()
		x := p.expr()
		c, ok := x.(*ast.Call)
		if !ok {
			p.errorf(pos, "defer needs a function call")
			return nil
		}
		return one(&ast.DeferStmt{Pos: pos, Call: c})
	case "else":
		p.errorf(pos, "else must be on the same line as the closing \"}\" of its if")
		p.next()
		return nil
	}
	return one(p.simple(false))
}

func (p *parser) varSpec() ast.Stmt {
	v := &ast.VarStmt{Pos: p.pos()}
	for {
		v.Names = append(v.Names, p.ident("variable name"))
		if !p.got(",") {
			break
		}
	}
	if !p.at("=") && !p.at(";") && !p.at("}") && !p.at(")") && !p.eof() {
		v.Type = p.typ()
	}
	if p.got("=") {
		v.Values = p.exprList()
	} else if v.Type == nil {
		p.expected("type or \"=\"")
	}
	return v
}

// simple parses an expression, assignment, short declaration, send or ++/--.
// With rangeOK it may also return a *ast.RangeStmt without a body.
func (p *parser) simple(rangeOK bool) ast.Stmt {
	pos := p.pos()
	lhs := p.exprList()
	t := p.tok()
	if t.kind == tOp {
		switch t.text {
		case ":=":
			p.next()
			var names []string
			for _, x := range lhs {
				if id, ok := x.(*ast.Ident); ok {
					names = append(names, id.Name)
				} else {
					p.errorf(x.Position(), "only names can be declared with \":=\"")
					names = append(names, "_")
				}
			}
			if rangeOK && p.got("range") {
				r := &ast.RangeStmt{Pos: pos, Key: names[0], X: p.header()}
				if len(names) == 2 {
					r.Value = names[1]
				} else if len(names) > 2 {
					p.errorf(pos, "range gives at most two variables")
				}
				return r
			}
			return &ast.VarStmt{Pos: pos, Names: names, Values: p.exprList(), Short: true}
		case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=", "&^=":
			p.next()
			if p.at("range") {
				p.errorf(p.pos(), "range variables are declared with \":=\"")
				p.next()
			}
			return &ast.AssignStmt{Pos: pos, Lhs: lhs, Op: t.text, Rhs: p.exprList()}
		}
	}
	if len(lhs) > 1 {
		p.expected("\":=\" or \"=\"")
	}
	switch {
	case p.got("++"):
		return &ast.IncDecStmt{Pos: pos, X: lhs[0], Inc: true}
	case p.got("--"):
		return &ast.IncDecStmt{Pos: pos, X: lhs[0]}
	case p.got("<-"):
		return &ast.SendStmt{Pos: pos, Chan: lhs[0], Value: p.expr()}
	}
	return &ast.ExprStmt{X: lhs[0]}
}

// funcStmt parses func name(params) result {..} inside a function.
func (p *parser) funcStmt() ast.Stmt {
	s := &ast.FuncStmt{Pos: p.pos()}
	p.next() // func
	s.Name = p.ident("function name")
	if p.at("[") {
		p.errorf(p.pos(), "a function inside a function can't have type parameters")
		p.typeParams()
	}
	ft := &ast.FuncType{Pos: s.Pos, Params: p.params()}
	ft.Result = p.result()
	s.Lit = &ast.FuncLit{Pos: s.Pos, Type: ft, Body: p.block()}
	return s
}

// atDestructuring reports whether a statement is "User{..} := x" or "(..) := x".
func (p *parser) atDestructuring() bool {
	j := 0
	if p.tok().kind == tIdent {
		j = 1
		if p.peek(j).is(".") && p.peek(j+1).kind == tIdent {
			j += 2
		}
		if p.peek(j).is("[") {
			j = p.past(p.i+j) - p.i
		}
		if !p.peek(j).is("{") {
			return false
		}
	} else if !p.at("(") {
		return false
	}
	return p.peek(p.past(p.i+j) - p.i).is(":=")
}

// past is the index of the token after the bracket that closes the one at j.
func (p *parser) past(j int) int {
	n := 0
	for ; j < len(p.toks); j++ {
		switch t := p.toks[j]; {
		case t.is("(") || t.is("[") || t.is("{"):
			n++
		case t.is(")") || t.is("]") || t.is("}"):
			if n--; n == 0 {
				return j + 1
			}
		}
	}
	return j
}

// atPattern reports whether an if or for header continues with "pattern := x".
// A plain list of names before ":=" is an ordinary declaration.
func (p *parser) atPattern() bool {
	n := 0
	for j := p.i; j < len(p.toks); j++ {
		t := p.toks[j]
		if t.kind == tEOF {
			break
		}
		if t.kind != tOp {
			continue
		}
		switch t.text {
		case "(", "[":
			n++
		case ")", "]":
			n--
		case ":=":
			if n != 0 {
				return false
			}
			for k, u := range p.toks[p.i:j] {
				if k%2 == 0 && u.kind != tIdent || k%2 == 1 && !u.is(",") {
					return true
				}
			}
			return false
		case "{":
			// "P{..} := x" is a struct pattern; anything else is the body.
			k := p.past(j)
			if j == p.i || !p.structName(j) || k >= len(p.toks) {
				return false
			}
			switch u := p.toks[k]; {
			case u.is(":=") || u.is(")") || u.is(",") || u.is("|"):
			default:
				return false
			}
			j = k - 1
		case "}", "=":
			return false
		case ";":
			if n <= 0 {
				return false
			}
		}
	}
	return false
}

// atRangePattern reports whether the ":=" of the pattern here is followed by
// range.
func (p *parser) atRangePattern() bool {
	for j := p.i; j < len(p.toks); j++ {
		if t := p.toks[j]; t.is(":=") {
			return j+1 < len(p.toks) && p.toks[j+1].is("range")
		} else if t.is(";") || t.kind == tEOF {
			return false
		}
	}
	return false
}

// rangePattern parses "k, (a, b) := range x": names, tuple and struct patterns.
func (p *parser) rangePattern() *ast.RangeStmt {
	r := &ast.RangeStmt{}
	one := func() (string, ast.Pattern) {
		switch pat := p.pattern().(type) {
		case *ast.WildPat:
			return "_", nil
		case *ast.BindPat:
			return pat.Name, nil
		case *ast.TuplePat, *ast.StructPat:
			return "", pat
		default:
			p.errorf(pat.Position(), "range declares names, a struct pattern or a tuple pattern")
			return "_", nil
		}
	}
	r.Key, r.KeyPat = one()
	if p.got(",") {
		r.Value, r.ValuePat = one()
	}
	p.expect(":=")
	p.expect("range")
	r.X = p.header()
	return r
}

// structName reports whether the "{" at j follows a type name.
func (p *parser) structName(j int) bool {
	t := p.toks[j-1]
	return t.kind == tIdent || t.is("]")
}

// patternHeader parses "pattern := x".
func (p *parser) patternHeader() (ast.Pattern, ast.Expr) {
	pat := p.pattern()
	switch pat.(type) {
	case *ast.BindPat, *ast.WildPat:
		p.errorf(pat.Position(), "this pattern always matches; use an ordinary declaration")
	}
	p.expect(":=")
	return pat, p.header()
}

func (p *parser) headerSimple(rangeOK bool) ast.Stmt {
	old := p.noLit
	p.noLit = true
	s := p.simple(rangeOK)
	p.noLit = old
	return s
}

// cond turns a header statement into its condition.
func (p *parser) cond(s ast.Stmt) ast.Expr {
	if es, ok := s.(*ast.ExprStmt); ok {
		return es.X
	}
	// Whatever is wrong with it may have been said already.
	if p.last.Line != s.Position().Line {
		p.errorf(s.Position(), "expected a condition, found a statement")
	}
	return p.bad(s.Position())
}

func (p *parser) ifStmt() *ast.IfStmt {
	s := &ast.IfStmt{Pos: p.pos()}
	p.next() // if
	if p.at("{") {
		p.expected("condition")
		s.Cond = p.bad(p.pos())
	} else {
		var st ast.Stmt
		if !p.atPattern() && !p.at(";") {
			st = p.headerSimple(false)
		}
		if p.got(";") {
			s.Init, st = st, nil
			if !p.atPattern() {
				st = p.headerSimple(false)
			}
		}
		switch {
		case st != nil:
			s.Cond = p.cond(st)
		case p.atPattern():
			s.Pat, s.X = p.patternHeader()
		default:
			p.expected("condition")
			s.Cond = p.bad(p.pos())
		}
	}
	if at := p.pos(); !p.at("{") && !p.eof() {
		p.expected("\"{\"")
		p.help(at, "the body of an if always has braces: if condition { .. }")
	}
	s.Then = p.block()
	if p.got("else") {
		switch {
		case p.at("if"):
			if p.enter() {
				s.Else = p.ifStmt()
				p.leave()
			}
		case p.at("{"):
			s.Else = p.block()
		default:
			p.expected("\"if\" or \"{\" after else")
		}
	}
	return s
}

func (p *parser) forStmt(pos ast.Pos, label string) ast.Stmt {
	p.next() // for
	f := &ast.ForStmt{Pos: pos, Label: label}
	switch {
	case p.at("{"):
	case p.at("range"):
		p.next()
		r := &ast.RangeStmt{Pos: pos, Label: label, X: p.header()}
		r.Body = p.block()
		return r
	case p.atPattern() && p.atRangePattern():
		r := p.rangePattern()
		r.Pos, r.Label = pos, label
		r.Body = p.block()
		return r
	case p.atPattern():
		f.Pat, f.X = p.patternHeader()
	default:
		var s ast.Stmt
		if !p.at(";") {
			s = p.headerSimple(true)
		}
		if r, ok := s.(*ast.RangeStmt); ok {
			r.Pos, r.Label = pos, label
			r.Body = p.block()
			return r
		}
		if p.got(";") {
			f.Init = s
			if !p.at(";") && !p.at("{") {
				f.Cond = p.header()
			}
			p.expect(";")
			if !p.at("{") {
				f.Post = p.headerSimple(false)
				if v, ok := f.Post.(*ast.VarStmt); ok {
					p.errorf(v.Pos, "cannot declare in the post statement of a for")
				}
			}
		} else if s != nil {
			f.Cond = p.cond(s)
		}
	}
	f.Body = p.block()
	return f
}

// cases parses the braces of a switch or select; head parses up to the ":".
func (p *parser) cases(head func(pos ast.Pos, isDefault bool), add func(*ast.Block)) {
	if !p.expect("{") {
		return
	}
	old := p.noLit
	p.noLit = false
	defer func() { p.noLit = old }()
	for !p.at("}") && !p.eof() && !p.atTopFunc() {
		if p.got(";") {
			continue
		}
		pos := p.pos()
		isDefault := p.at("default")
		if !isDefault && !p.at("case") {
			p.expected("\"case\", \"default\" or \"}\"")
			p.next()
			p.syncStmt()
			continue
		}
		p.next()
		head(pos, isDefault)
		b := &ast.Block{Pos: p.pos()}
		if !p.expect(":") {
			p.syncStmt()
		}
		b.Stmts = p.stmts()
		b.End = p.pos()
		add(b)
	}
	p.expect("}")
}

func (p *parser) switchStmt(label string) ast.Stmt {
	s := &ast.SwitchStmt{Pos: p.pos(), Label: label}
	p.next() // switch
	if !p.at("{") {
		var st ast.Stmt
		if !p.at(";") {
			st = p.headerSimple(false)
		}
		if p.got(";") {
			s.Init, st = st, nil
			if !p.at("{") {
				st = p.headerSimple(false)
			}
		}
		if st != nil {
			s.Tag = p.cond(st)
		}
	}
	var c *ast.SwitchCase
	p.cases(func(pos ast.Pos, isDefault bool) {
		c = &ast.SwitchCase{Pos: pos, Default: isDefault}
		if !isDefault {
			c.Values = p.exprList()
		}
	}, func(b *ast.Block) {
		c.Body = b
		s.Cases = append(s.Cases, c)
	})
	return s
}

func (p *parser) selectStmt(label string) ast.Stmt {
	s := &ast.SelectStmt{Pos: p.pos(), Label: label}
	p.next() // select
	var c *ast.SelectCase
	p.cases(func(pos ast.Pos, isDefault bool) {
		c = &ast.SelectCase{Pos: pos, Default: isDefault}
		if isDefault {
			return
		}
		recv := func(x ast.Expr) bool {
			u, ok := x.(*ast.Unary)
			if ok && u.Op == "<-" {
				c.Chan = u.X
				return true
			}
			return false
		}
		switch st := p.simple(false).(type) {
		case *ast.SendStmt:
			c.Send, c.Chan, c.Value = true, st.Chan, st.Value
			return
		case *ast.ExprStmt:
			if recv(st.X) {
				return
			}
		case *ast.VarStmt:
			if len(st.Names) == 1 && len(st.Values) == 1 && recv(st.Values[0]) {
				c.Name = st.Names[0]
				return
			}
		}
		p.errorf(pos, "a select case is \"v := <-ch\", \"<-ch\" or \"ch <- v\"")
		c.Chan = p.bad(pos)
	}, func(b *ast.Block) {
		c.Body = b
		s.Cases = append(s.Cases, c)
	})
	return s
}

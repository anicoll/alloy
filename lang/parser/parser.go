// Package parser turns Alloy source into the syntax tree of package ast.
package parser

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
)

const (
	maxErrors = 20
	maxDepth  = 1000
)

type parser struct {
	path  string
	d     *diag.List
	toks  []token
	i     int
	nerr  int
	last  ast.Pos // position of the last error
	depth int
	noLit bool // in an if/for/switch/match header, where "T{" is not a literal
	inArm bool // in a match arm body, where "," may separate arms
	// roles records, for the formatter, what each token is used as. It is nil
	// unless Format is parsing.
	roles []role
}

// role tells apart the uses of one token that are spaced differently.
type role uint8

const (
	roleNone      role = iota
	roleUnary          // a prefix operator: -x, *T, &T, ...T
	rolePostfix        // the "..." of a spread argument
	roleAttach         // "(" or "[" that belongs to what is before it
	roleDetach         // the "(" of a receiver
	roleTypeOpen       // the "[" that starts []T or [n]T
	roleTypeClose      // the "]" of []T, [n]T and map[K]
	roleLit            // the braces of a composite literal
	roleSlice          // the ":" of x[lo:hi]
	rolePattern        // the "|" of an or-pattern
)

// mark gives the token at i a role.
func (p *parser) mark(i int, r role) {
	if p.roles != nil && i >= 0 && i < len(p.roles) {
		p.roles[i] = r
	}
}

// ParseFile parses one source file. It always returns a File; errors go to d.
func ParseFile(path string, src []byte, d *diag.List) *ast.File {
	p := &parser{path: path, d: d}
	p.toks = lex(path, src, p.errorf)
	if p.nerr >= maxErrors {
		p.i = len(p.toks) - 1
	}
	f := p.file()
	attachDocs(f, src)
	return f
}

// attachDocs fills the Doc of each top-level declaration with the // comment
// lines directly above it, as the doc tool shows them. A blank line ends the
// block, so a comment about the file at large is not attached to the first
// declaration. Only line comments count; block comments are not documentation.
func attachDocs(f *ast.File, src []byte) {
	lines := strings.Split(string(src), "\n")
	docAbove := func(line int) string {
		first := line - 1
		for first > 0 && strings.HasPrefix(strings.TrimSpace(lines[first-1]), "//") {
			first--
		}
		var out []string
		for _, l := range lines[first : line-1] {
			l = strings.TrimPrefix(strings.TrimSpace(l), "//")
			out = append(out, strings.TrimRight(strings.TrimPrefix(l, " "), " \r"))
		}
		return strings.Join(out, "\n")
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			d.Doc = docAbove(d.Pos.Line)
		case *ast.TypeDecl:
			d.Doc = docAbove(d.Pos.Line)
		case *ast.ConstDecl:
			d.Doc = docAbove(d.Pos.Line)
		}
	}
}

// ---- token helpers ----

func (p *parser) tok() token { return p.toks[p.i] }

func (p *parser) peek(n int) token { return p.toks[min(p.i+n, len(p.toks)-1)] }

func (p *parser) posOf(t token) ast.Pos { return ast.Pos{File: p.path, Line: t.line, Col: t.col} }
func (p *parser) pos() ast.Pos          { return p.posOf(p.tok()) }
func (p *parser) eof() bool             { return p.tok().kind == tEOF }

func (t token) is(s string) bool { return t.kind == tOp && t.text == s }

func (p *parser) at(s string) bool { return p.tok().is(s) }

func (p *parser) next() token {
	t := p.tok()
	if p.i < len(p.toks)-1 {
		p.i++
	}
	return t
}

func (p *parser) got(s string) bool {
	if p.at(s) {
		p.next()
		return true
	}
	return false
}

func describe(t token) string {
	switch {
	case t.kind == tEOF:
		return "end of file"
	case t.auto:
		return "newline"
	case t.kind == tString:
		return "string literal"
	case t.kind == tOp && keywords[t.text]:
		return "keyword " + t.text
	}
	return fmt.Sprintf("%q", t.text)
}

func (p *parser) errorf(pos ast.Pos, format string, args ...any) {
	if p.nerr >= maxErrors || pos == p.last {
		return
	}
	p.last = pos
	p.nerr++
	p.d.Errorf(pos, format, args...)
	if p.nerr == maxErrors && p.toks != nil {
		p.d.Errorf(pos, "too many errors; giving up on this file")
		p.i = len(p.toks) - 1
	}
}

// help adds advice to the error just reported at pos.
func (p *parser) help(pos ast.Pos, format string, args ...any) {
	if n := len(p.d.Diags); n > 0 && p.d.Diags[n-1].Pos == pos {
		p.d.Diags[n-1].Help = fmt.Sprintf(format, args...)
	}
}

func (p *parser) expected(what string) {
	p.errorf(p.pos(), "expected %s, found %s", what, describe(p.tok()))
}

func (p *parser) expect(s string) bool {
	if p.got(s) {
		return true
	}
	p.expected(fmt.Sprintf("%q", s))
	return false
}

func (p *parser) ident(what string) string {
	if p.tok().kind == tIdent {
		return p.next().text
	}
	p.expected(what)
	if t := p.tok(); t.kind == tOp && keywords[t.text] {
		p.help(p.pos(), "%s is a keyword of Alloy and can't be a name", t.text)
		p.next()
	}
	return "_"
}

// member is a name after "." or of a method, where keywords are allowed.
func (p *parser) member(what string) string {
	if t := p.tok(); t.kind == tIdent || t.kind == tOp && keywords[t.text] {
		p.next()
		return t.text
	}
	p.expected(what)
	return "_"
}

// enter guards recursion. When the nesting is too deep it gives up on the file.
func (p *parser) enter() bool {
	p.depth++
	if p.depth > maxDepth {
		p.errorf(p.pos(), "code is nested too deeply")
		p.i = len(p.toks) - 1
		return false
	}
	return true
}

func (p *parser) leave() { p.depth-- }

// list parses "item, item, ..." up to and including close.
func (p *parser) list(close string, item func()) {
	old := p.noLit
	p.noLit = false
	for !p.at(close) && !p.eof() {
		start := p.i
		item()
		if !p.got(",") {
			// The line ended without the comma Go wants there too: say so once
			// and go on as if it were there.
			if t := p.tok(); t.auto && close == "}" && p.peek(1).kind != tEOF && !startsDecl(p.peek(1)) && p.peek(1).col > 1 {
				p.errorf(p.pos(), "expected \",\" or %q before the end of the line", close)
				p.next()
				continue
			}
			break
		}
		if p.i == start {
			p.next()
		}
	}
	p.noLit = old
	if !p.got(close) {
		if t := p.tok(); t.auto {
			p.errorf(p.pos(), "expected \",\" or %q before the end of the line", close)
		} else {
			p.expected(fmt.Sprintf("\",\" or %q", close))
		}
		p.skipPast(close)
	}
}

// skipPast moves past the matching close bracket if it is near, staying inside
// the current line.
func (p *parser) skipPast(close string) {
	for n := 0; !p.eof(); p.next() {
		t := p.tok()
		switch {
		case t.is("(") || t.is("[") || t.is("{"):
			n++
		case t.is(")") || t.is("]") || t.is("}"):
			if n == 0 {
				if t.is(close) {
					p.next()
				}
				return
			}
			n--
		case t.is(";") && n == 0:
			return
		}
	}
}

// ---- file and declarations ----

func (p *parser) file() *ast.File {
	f := &ast.File{Path: p.path}
	for p.got(";") {
	}
	if p.got("package") {
		f.Package = p.ident("package name")
		p.endDecl()
	} else {
		p.expected("\"package\" clause")
	}
	for p.at("import") {
		p.next()
		p.group(func(int) {
			im := &ast.Import{Pos: p.pos()}
			if p.at(".") {
				p.errorf(p.pos(), "there are no dot imports; write strings.ToUpper(..) with the package's name")
				p.next()
			}
			if p.tok().kind == tIdent {
				im.Name = p.next().text
			}
			if p.tok().kind != tString {
				p.expected("import path string")
				return
			}
			im.Path = p.next().str
			f.Imports = append(f.Imports, im)
		})
		p.endDecl()
	}
	for !p.eof() {
		if p.got(";") {
			continue
		}
		start, n := p.i, p.nerr
		p.decl(f)
		if p.nerr > n && !p.at(";") && !p.eof() && !(p.i > 0 && p.toks[p.i-1].is(";")) {
			p.syncDecl()
		} else {
			p.endDecl()
		}
		if p.i == start {
			p.next()
		}
	}
	return f
}

func (p *parser) endDecl() {
	// Recovery from a bad declaration may already stand on the next one.
	if p.i > 0 && p.toks[p.i-1].is(";") && startsDecl(p.tok()) {
		return
	}
	if !p.got(";") && !p.eof() {
		p.expected("newline")
		p.syncDecl()
	}
}

func startsDecl(t token) bool {
	return t.is("func") || t.is("type") || t.is("const") || t.is("extern") || t.is("var") || t.is("import")
}

func (p *parser) syncDecl() {
	for !p.eof() {
		if t := p.tok(); t.col == 1 && startsDecl(t) {
			return
		}
		p.next()
	}
}

// group parses one spec or a parenthesised group of them.
func (p *parser) group(spec func(i int)) {
	if !p.got("(") {
		spec(0)
		return
	}
	for i := 0; !p.at(")") && !p.eof(); i++ {
		start := p.i
		spec(i)
		if !p.at(")") && !p.got(";") {
			p.expected("newline or \")\"")
			p.skipPast(")")
			p.got(";")
		}
		if p.i == start {
			p.next()
		}
	}
	p.expect(")")
}

func (p *parser) decl(f *ast.File) {
	switch {
	case p.at("func"):
		f.Decls = append(f.Decls, p.funcDecl(p.pos(), false))
	case p.at("extern"):
		pos := p.pos()
		p.next()
		if !p.at("func") {
			p.expected("\"func\" after extern")
			return
		}
		f.Decls = append(f.Decls, p.funcDecl(pos, true))
	case p.at("type"):
		p.next()
		p.group(func(int) { f.Decls = append(f.Decls, p.typeSpec()) })
	case p.at("const"):
		for _, c := range p.constDecls() {
			f.Decls = append(f.Decls, c)
		}
	case p.at("var"):
		p.errorf(p.pos(), "package variables are not allowed; use const or a local variable")
		p.next()
		p.syncDecl()
	case p.at("import"):
		p.errorf(p.pos(), "imports must come before other declarations")
		p.next()
		p.syncDecl()
	default:
		p.expected("declaration (func, type, const or extern func)")
		p.next()
		p.syncDecl()
	}
}

func (p *parser) constDecls() []*ast.ConstDecl {
	p.next() // const
	var out []*ast.ConstDecl
	var prevType ast.TypeExpr
	var prev []ast.Expr
	p.group(func(i int) {
		var names []*ast.ConstDecl
		for {
			c := &ast.ConstDecl{Pos: p.pos(), Iota: i}
			c.Name = p.ident("constant name")
			names = append(names, c)
			if !p.got(",") {
				break
			}
		}
		var typ ast.TypeExpr
		if !p.at("=") && !p.at(";") && !p.at(")") && !p.eof() {
			typ = p.typ()
		}
		var vals []ast.Expr
		if p.got("=") {
			vals = p.exprList()
			if len(vals) != len(names) {
				p.errorf(names[0].Pos, "%d constant names but %d values", len(names), len(vals))
			}
		} else if typ == nil && len(names) == len(prev) {
			typ, vals = prevType, prev
		} else {
			p.errorf(names[0].Pos, "constant %s needs a value", names[0].Name)
		}
		prevType, prev = typ, vals
		for j, c := range names {
			if j < len(vals) {
				c.Type, c.Value = typ, vals[j]
				out = append(out, c)
			}
		}
	})
	return out
}

func (p *parser) typeSpec() *ast.TypeDecl {
	d := &ast.TypeDecl{Pos: p.pos()}
	d.Name = p.ident("type name")
	if p.at("[") && p.peek(1).kind == tIdent {
		if t := p.peek(2); t.kind == tIdent || t.is(",") || t.is("interface") {
			d.TypeParams = p.typeParams()
		}
	}
	if p.at("=") {
		if d.TypeParams != nil {
			p.errorf(p.pos(), "a type alias can't have type parameters")
		}
		p.next()
		d.Alias = true
	}
	d.Type = p.typ()
	return d
}

func (p *parser) typeParams() []ast.TypeParam {
	p.mark(p.i, roleAttach)
	p.expect("[")
	var out []ast.TypeParam
	pending := 0
	p.list("]", func() {
		tp := ast.TypeParam{Pos: p.pos()}
		tp.Name = p.ident("type parameter name")
		out = append(out, tp)
		if p.at(",") || p.at("]") {
			pending++
			return
		}
		c := p.typ()
		switch c.(type) {
		case *ast.NamedType, *ast.InterfaceType:
		default:
			p.errorf(c.Position(), "a constraint is any, comparable, ordered, number or an interface")
		}
		for j := len(out) - 1 - pending; j < len(out); j++ {
			out[j].Constraint = c
		}
		pending = 0
	})
	if pending > 0 {
		p.errorf(out[len(out)-1].Pos, "type parameter %s needs a constraint, such as any", out[len(out)-1].Name)
		for j := range out {
			if out[j].Constraint == nil {
				out[j].Constraint = &ast.NamedType{Pos: out[j].Pos, Name: "any"}
			}
		}
	}
	if len(out) == 0 {
		p.errorf(p.pos(), "empty type parameter list")
	}
	return out
}

func (p *parser) funcDecl(pos ast.Pos, extern bool) *ast.FuncDecl {
	nerr := p.nerr
	p.next() // func
	f := &ast.FuncDecl{Pos: pos, Extern: extern}
	if p.at("[") {
		f.TypeParams = p.typeParams()
	}
	if p.at("(") {
		rpos, ri := p.pos(), p.i
		ps := p.params()
		p.mark(ri, roleDetach)
		if len(ps) == 1 {
			f.Recv = &ps[0]
		} else {
			p.errorf(rpos, "a method has exactly one receiver")
		}
		f.Name = p.member("method name")
	} else {
		f.Name = p.ident("function name")
	}
	if p.at("[") {
		if f.TypeParams != nil {
			p.errorf(p.pos(), "type parameters given twice")
		}
		f.TypeParams = p.typeParams()
	}
	f.Params = p.params()
	f.Result = p.result()
	switch {
	case extern:
		if p.at("{") {
			p.errorf(p.pos(), "an extern func has no body")
			p.block()
		}
	case p.at("{"):
		p.noLit = false
		f.Body = p.block()
	default:
		if p.nerr == nerr {
			at := p.pos()
			p.expected("\"{\" to start the function body")
			p.help(at, "the \"{\" goes on the same line as func")
		}
		f.Body = &ast.Block{Pos: p.pos(), End: p.pos()}
	}
	return f
}

// ---- types ----

func startsType(t token) bool {
	if t.kind == tIdent {
		return true
	}
	if t.kind != tOp {
		return false
	}
	switch t.text {
	case "*", "[", "(", "&", "&&", "<-", "map", "chan", "func", "struct", "enum", "interface":
		return true
	}
	return false
}

func (p *parser) result() ast.TypeExpr {
	if startsType(p.tok()) {
		return p.typ()
	}
	return nil
}

// namedParam reports whether the identifier at the current position is a
// parameter name, as opposed to the start of a type.
func (p *parser) namedParam() bool {
	if p.tok().kind != tIdent {
		return false
	}
	t := p.peek(1)
	if t.is("mut") || t.is("own") || t.is("...") {
		return true
	}
	if !t.is("[") {
		return startsType(t)
	}
	// "a []T" and "a [4]T" are named; "Stack[T]" is a type.
	if p.peek(2).is("]") {
		return true
	}
	n := 0
	for j := p.i + 1; j < len(p.toks); j++ {
		switch u := p.toks[j]; {
		case u.is("["):
			n++
		case u.is("]"):
			if n--; n == 0 {
				return startsType(p.peek(j + 1 - p.i))
			}
		case u.is(";"), u.kind == tEOF:
			return false
		}
	}
	return false
}

func (p *parser) params() []ast.Param {
	p.mark(p.i, roleAttach)
	if !p.expect("(") {
		return nil
	}
	var out []ast.Param
	named := false
	p.list(")", func() {
		a := ast.Param{Pos: p.pos()}
		if p.namedParam() {
			a.Name = p.next().text
			named = true
		}
		if p.got("mut") {
			a.Mode = ast.ModeMut
		} else if p.got("own") {
			a.Mode = ast.ModeOwn
		}
		at, ai := p.pos(), p.i
		if p.got("...") {
			p.mark(ai, roleUnary)
			if a.Mode == ast.ModeMut {
				p.errorf(at, "a variadic parameter can't be mut")
			}
			a.Variadic = true
			a.Type = &ast.ListType{Pos: at, Elem: p.typ()}
		} else {
			a.Type = p.typ()
		}
		out = append(out, a)
	})
	for i, a := range out {
		if a.Variadic && i != len(out)-1 {
			p.errorf(a.Pos, "only the last parameter can be variadic")
		}
	}
	if !named {
		return out
	}
	// "a, b int": the bare names before a named parameter share its type.
	start := 0
	for i := range out {
		if out[i].Name == "" {
			continue
		}
		if out[i].Variadic && i > start {
			p.errorf(out[i].Pos, "a variadic parameter needs its own type: write a T, b ...T")
		}
		for j := start; j < i; j++ {
			n, ok := out[j].Type.(*ast.NamedType)
			if !ok || n.Pkg != "" || n.Args != nil || out[j].Mode != ast.ModeBorrow {
				p.errorf(out[j].Pos, "parameters must be all named or all unnamed")
				continue
			}
			out[j] = ast.Param{Pos: out[j].Pos, Name: n.Name, Mode: out[i].Mode, Type: out[i].Type}
		}
		start = i + 1
	}
	if start < len(out) {
		p.errorf(out[start].Pos, "parameters must be all named or all unnamed")
	}
	return out
}

func (p *parser) typ() ast.TypeExpr {
	pos := p.pos()
	bad := &ast.NamedType{Pos: pos, Name: "_"}
	if !p.enter() {
		return bad
	}
	defer p.leave()
	t := p.tok()
	if t.kind == tIdent {
		p.next()
		n := &ast.NamedType{Pos: pos, Name: t.text}
		if p.got(".") {
			n.Pkg, n.Name = n.Name, p.ident("type name")
		}
		if p.at("[") {
			p.mark(p.i, roleAttach)
			p.next()
			p.list("]", func() { n.Args = append(n.Args, p.typ()) })
			if n.Args == nil {
				p.errorf(pos, "empty type argument list")
			}
		}
		return n
	}
	if t.kind != tOp {
		p.expected("type")
		return bad
	}
	const direction = "channels have no direction: write chan T"
	switch t.text {
	case "<-":
		p.errorf(pos, direction)
		p.next()
		return p.typ()
	case "*":
		p.mark(p.i, roleUnary)
		p.next()
		return &ast.BoxType{Pos: pos, Elem: p.typ()}
	case "&":
		p.mark(p.i, roleUnary)
		p.next()
		mut := p.got("mut")
		return &ast.RefType{Pos: pos, Mut: mut, Elem: p.typ()}
	case "&&":
		p.mark(p.i, roleUnary)
		p.next()
		mut := p.got("mut")
		inner := pos
		inner.Col++
		return &ast.RefType{Pos: pos, Elem: &ast.RefType{Pos: inner, Mut: mut, Elem: p.typ()}}
	case "[":
		p.mark(p.i, roleTypeOpen)
		p.next()
		if p.at("]") {
			p.mark(p.i, roleTypeClose)
		}
		if p.got("]") {
			return &ast.ListType{Pos: pos, Elem: p.typ()}
		}
		if p.got("...") {
			p.expect("]")
			return &ast.ArrayType{Pos: pos, Elem: p.typ()}
		}
		old := p.noLit
		p.noLit = false
		n := p.expr()
		p.noLit = old
		p.mark(p.i, roleTypeClose)
		p.expect("]")
		return &ast.ArrayType{Pos: pos, Len: n, Elem: p.typ()}
	case "map":
		p.next()
		p.mark(p.i, roleAttach)
		p.expect("[")
		k := p.typ()
		p.mark(p.i, roleTypeClose)
		p.expect("]")
		return &ast.MapType{Pos: pos, Key: k, Value: p.typ()}
	case "chan":
		p.next()
		if at := p.pos(); p.got("<-") {
			p.errorf(at, direction)
		}
		return &ast.ChanType{Pos: pos, Elem: p.typ()}
	case "(":
		p.next()
		var elems []ast.TypeExpr
		p.list(")", func() {
			if p.namedParam() {
				p.errorf(p.pos(), "results have no names; write only the types")
				p.next()
			}
			elems = append(elems, p.typ())
		})
		if len(elems) == 1 {
			return elems[0]
		}
		return &ast.TupleType{Pos: pos, Elems: elems}
	case "func":
		p.next()
		ps := p.params()
		return &ast.FuncType{Pos: pos, Params: ps, Result: p.result()}
	case "struct":
		p.next()
		return p.structType(pos)
	case "enum":
		p.next()
		return p.enumType(pos)
	case "interface":
		p.next()
		return p.interfaceType(pos)
	}
	p.expected("type")
	return bad
}

// body parses "{ item; item }" for type bodies.
func (p *parser) body(commas bool, item func()) {
	if !p.expect("{") {
		return
	}
	for !p.at("}") && !p.eof() {
		if p.got(";") || commas && p.got(",") {
			continue
		}
		if at := p.pos(); p.got(",") {
			p.errorf(at, "fields and methods go one per line, without commas")
			continue
		}
		start := p.i
		item()
		if at := p.pos(); !commas && p.at(",") {
			p.errorf(at, "fields and methods go one per line, without commas")
			p.next()
			continue
		}
		if !p.at("}") && !p.got(";") && !(commas && p.got(",")) {
			p.expected("newline or \"}\"")
			p.skipPast("}")
			// skipPast consumed the closing brace if it got there
			if p.i > 0 && p.toks[p.i-1].is("}") {
				return
			}
		}
		if p.i == start {
			p.next()
		}
	}
	p.expect("}")
}

func (p *parser) structType(pos ast.Pos) *ast.StructType {
	s := &ast.StructType{Pos: pos}
	p.body(false, func() {
		if p.at("*") || p.tok().kind == tIdent && !p.namedParam() && !p.peek(1).is(",") {
			f := ast.Field{Pos: p.pos(), Embedded: true}
			f.Type = p.typ()
			f.Name = embeddedName(f.Type)
			if f.Name == "" {
				p.errorf(f.Pos, "an embedded field is a named type T or *T")
				return
			}
			f.Tag, f.TagText = p.tag()
			s.Fields = append(s.Fields, f)
			return
		}
		var fs []ast.Field
		for {
			f := ast.Field{Pos: p.pos()}
			f.Name = p.ident("field name")
			fs = append(fs, f)
			if !p.got(",") {
				break
			}
		}
		t := p.typ()
		tag, text := p.tag()
		for _, f := range fs {
			f.Type, f.Tag, f.TagText = t, tag, text
			s.Fields = append(s.Fields, f)
		}
	})
	return s
}

func embeddedName(t ast.TypeExpr) string {
	if b, ok := t.(*ast.BoxType); ok {
		t = b.Elem
	}
	if n, ok := t.(*ast.NamedType); ok && n.Name != "_" {
		return n.Name
	}
	return ""
}

// tag reads the optional string after a field: decoded, and as written.
func (p *parser) tag() (tag, text string) {
	if p.tok().kind == tString {
		t := p.next()
		return t.str, t.text
	}
	return "", ""
}

func (p *parser) enumType(pos ast.Pos) *ast.EnumType {
	e := &ast.EnumType{Pos: pos}
	p.body(true, func() {
		v := ast.Variant{Pos: p.pos()}
		v.Name = p.ident("variant name")
		p.mark(p.i, roleAttach)
		if p.got("(") {
			p.list(")", func() { v.Types = append(v.Types, p.typ()) })
		}
		e.Variants = append(e.Variants, v)
	})
	return e
}

func (p *parser) interfaceType(pos ast.Pos) *ast.InterfaceType {
	it := &ast.InterfaceType{Pos: pos}
	p.body(false, func() {
		m := &ast.FuncDecl{Pos: p.pos()}
		if p.tok().kind == tIdent && !p.peek(1).is("(") {
			it.Embeds = append(it.Embeds, p.typ())
			if p.at("|") {
				p.errorf(p.pos(), "an interface can't list types; use the constraint ordered, number or comparable")
			}
			return
		}
		if p.got("mut") {
			m.Recv = &ast.Param{Pos: m.Pos, Mode: ast.ModeMut}
		}
		m.Name = p.member("method name")
		m.Params = p.params()
		m.Result = p.result()
		it.Methods = append(it.Methods, m)
	})
	return it
}

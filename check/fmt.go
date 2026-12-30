package check

import (
	"fmt"
	"go/constant"
	"strings"
	"unicode/utf8"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// The fmt functions are expanded here, from the static types of their
// arguments: a block that makes a sink, calls one method per piece, and hands
// the sink to stdout, stderr, a string or an error. For Append the sink is the
// list itself.

type fmtFunc struct {
	dest   string // prelude function that takes the sink; "" = first argument is a writer, intoList = a []byte
	format bool   // the first argument is a format string
	line   bool   // spaces between arguments and a newline
}

var fmtFuncs = map[string]fmtFunc{
	"Println": {"__fmt_stdout", false, true}, "Print": {"__fmt_stdout", false, false}, "Printf": {"__fmt_stdout", true, false},
	"Eprintln": {"__fmt_stderr", false, true}, "Eprint": {"__fmt_stderr", false, false}, "Eprintf": {"__fmt_stderr", true, false},
	"Sprintln": {"__fmt_string", false, true}, "Sprint": {"__fmt_string", false, false}, "Sprintf": {"__fmt_string", true, false},
	"Fprintln": {"", false, true}, "Fprint": {"", false, false}, "Fprintf": {"", true, false},
	"Errorf":   {"__fmt_error", true, false},
	"Appendln": {intoList, false, true}, "Append": {intoList, false, false}, "Appendf": {intoList, true, false},
}

// intoList is the prelude function that makes a []byte a sink.
const intoList = "__fmt_on"

// Flags of the sink's methods (docs/CONTRACTS.md).
const (
	flagMinus = 1
	flagZero  = 2
	flagPlus  = 4
	flagSharp = 8
	flagUpper = 16
	flagQuote = 32
	flagSpace = 64
)

// spec is one % verb. widthOp and precOp are set for *; with starred they are
// the width and precision themselves, checked already.
type spec struct {
	verb            byte
	width, prec     int
	flags           int
	widthOp, precOp *opd
	starred         bool
}

func plainSpec() *spec { return &spec{verb: 'v', prec: -1} }

func (s *spec) plain() bool {
	return s.width == 0 && s.prec < 0 && s.flags&^flagPlus == 0 && s.widthOp == nil && s.precOp == nil
}

func (f *fn) fmtSink(pos ast.Pos) *opd {
	return f.hidden("f", f.preludeCall(pos, "__fmt_new"))
}

func (f *fn) sinkCall(sink *opd, name string, pos ast.Pos, args ...*opd) {
	as := make([]arg, len(args))
	for i, o := range args {
		as[i].o = o
	}
	s := *sink
	s.pos = pos
	f.emitOK(pos, f.callMethod(&s, name, as, nil, pos))
}

func (f *fn) fmtRaw(sink *opd, s string, pos ast.Pos) {
	if s != "" {
		f.sinkCall(sink, "raw", pos, f.strOpd(s, pos))
	}
}

// piece is literal text or a formatted argument.
type piece struct {
	text string
	o    *opd
	sp   *spec
}

func (f *fn) fmtCall(name string, args []arg, pos ast.Pos) *opd {
	return f.fmtInto(name, args, pos, nil)
}

// wrapError is errorf("context: %w", e): e with context in front. It still is
// what e is, while %v only puts in the text.
func (f *fn) wrapError(ps []piece, pos ast.Pos) *opd {
	c := f.c
	last := ps[len(ps)-1]
	ps = ps[:len(ps)-1]
	wrong := last.o == nil || last.sp.verb != 'w' || !last.sp.plain()
	for _, p := range ps {
		wrong = wrong || p.o != nil && p.sp.verb == 'w'
	}
	if n := len(ps) - 1; n >= 0 && !wrong {
		text, colon := strings.CutSuffix(ps[n].text, ": ")
		wrong = ps[n].o != nil || !colon
		ps[n].text = text
	}
	if wrong {
		return f.bad(pos, "errorf: %%w can only be the last thing in the format, after a colon and a space").
			help(f, "errorf(\"context: %w\", e) keeps what e is; %v puts in only its text")
	}
	o := f.noRef(last.o)
	if o.t == nil || !c.isPrelude(o.t, "error") && c.anyMethod(o.t, "Error").obj == nil {
		return f.bad(o.pos, "errorf: %%w needs an error, not %s", f.describe(o))
	}
	return f.blockExpr(pos, func() *opd {
		et := c.preludeType(pos, "error")
		x := f.use(f.cloneOf(o, o.pos), et, "%w")
		if x.Type() == c.bad {
			return c.badOpd(pos)
		}
		e := val(x, et, pos)
		if len(ps) == 0 {
			return e
		}
		sink := f.fmtSink(pos)
		f.fmtPieces(sink, ps, pos)
		s := f.hidden("s", f.preludeCall(pos, "__fmt_string", f.moveOf(sink)))
		return f.callMethod(e, "context", []arg{{o: s}}, nil, pos)
	})
}

// appendedTo checks the list that fmt.Append takes over.
func (f *fn) appendedTo(name string, a *arg, pos ast.Pos) *opd {
	c := f.c
	want := c.U.List(c.tByte)
	o := f.argOpd(a, want)
	if o.isBad(c) {
		return o
	}
	if o.t == nil || f.noRef(o).t != want {
		return f.bad(o.pos, "fmt.%s needs a []byte, not %s", name, f.describe(o))
	}
	if o.place && (o.t.Kind == types.Ref || o.v == nil || !o.v.owned) {
		return f.bad(pos, "fmt.%s takes over the list, but %s is borrowed here", name, o.text()).
			help(f, "assign the result to it: "+o.text()+" = fmt."+name+"("+o.text()+", ..)")
	}
	if !o.place && o.t.Kind == types.Ref {
		return f.bad(pos, "fmt.%s takes over the list, but %s is only borrowed", name, o.text()).help(f, "clone it first: "+o.text()+".clone()")
	}
	return o
}

// fmtAppendInPlace turns xs = fmt.Appendf(xs, ..) into writing at the end of
// xs, which then needn't be owned.
func (f *fn) fmtAppendInPlace(lhs ast.Expr, p *opd, rhs arg, pos ast.Pos) bool {
	call, ok := rhs.e.(*ast.Call)
	if !ok || p.t != f.c.U.List(f.c.tByte) && !(p.t.Kind == types.Ref && p.t.Elem == f.c.U.List(f.c.tByte)) || !simplePlace(lhs) {
		return false
	}
	name, ok := f.fmtAppendTo(lhs, call)
	if !ok {
		return false
	}
	q := *p
	q.name = exprString(lhs)
	f.emitOK(pos, f.fmtInto(name, argsOf(call.Args[1:]), call.Fun.(*ast.Selector).X.Position(), &q))
	return true
}

// fmtAppendTo reports whether call is fmt.Append, Appendf or Appendln of lhs
// itself, and which.
func (f *fn) fmtAppendTo(lhs ast.Expr, call *ast.Call) (string, bool) {
	sel, ok := call.Fun.(*ast.Selector)
	if !ok || call.Spread || len(call.Args) == 0 || fmtFuncs[sel.Name].dest != intoList || exprString(call.Args[0]) != exprString(lhs) {
		return "", false
	}
	im := f.importOf(sel.X)
	return sel.Name, im != nil && im.pkg.path == "fmt" && im.pkg.kind == pkgStd
}

// early evaluates an argument of fmt.Append before the list is lent to the
// sink, so that it may say len(b), b[0] or words[len(b) - 1]. A value that
// isn't copied stays where it is, and only its indexes are evaluated now.
func (f *fn) early(o *opd) *opd {
	if o == nil || o.cv != nil {
		return o
	}
	if o.t == nil {
		x := f.toValue(o)
		if x.Type() == f.c.bad {
			return o
		}
		o = f.typed(o, x.Type())
	}
	if o.place && !f.c.isCopy(o.t) {
		f.earlyIndexes(o.x, o.pos)
		return o
	}
	return f.hidden("an argument", o)
}

func (f *fn) earlyIndexes(x hir.Expr, pos ast.Pos) {
	switch x := x.(type) {
	case *hir.Field:
		f.earlyIndexes(x.X, pos)
	case *hir.Deref:
		f.earlyIndexes(x.X, pos)
	case *hir.Index:
		f.earlyIndexes(x.X, pos)
		if _, ok := x.I.(*hir.Const); !ok {
			x.I = f.take(f.hidden("an argument", val(x.I, x.I.Type(), pos)), "")
		}
	}
}

// fmtInto is fmtCall; into is the list that Append writes to in place, and is
// then not among args.
func (f *fn) fmtInto(name string, args []arg, pos ast.Pos, into *opd) *opd {
	c := f.c
	ff := fmtFuncs[name]
	var w *opd
	if ff.dest == intoList && into == nil {
		if len(args) == 0 {
			return f.bad(pos, "fmt.%s needs a []byte", name)
		}
		w = f.appendedTo(name, &args[0], pos)
		args = args[1:]
		if w.isBad(c) {
			return w
		}
	}
	if ff.dest == "" {
		if len(args) == 0 {
			return f.bad(pos, "fmt.%s needs a writer", name)
		}
		if u, ok := args[0].e.(*ast.Unary); ok && u.Op == "&" {
			args[0].e = u.X // Go passes &b for a strings.Builder
		}
		w = f.argOpd(&args[0], nil)
		args = args[1:]
		if w.isBad(c) {
			return w
		}
	}
	var ps []piece
	ok := true
	if ff.format {
		if len(args) == 0 {
			return f.bad(pos, "%s needs a format string", name)
		}
		fo := f.argOpd(&args[0], nil)
		for i := range args[1:] {
			ok = !f.argOpd(&args[i+1], nil).isBad(c) && ok
		}
		if fo.isBad(c) || !ok {
			return c.badOpd(pos)
		}
		if fo.cv == nil || fo.cv.Kind() != constant.String {
			h := f.errf(fo.pos, "the format string of %s must be a constant", name)
			if len(args) == 1 {
				h.Help = "to print a string as it is, use \"%s\" as the format"
			}
			return c.badOpd(pos)
		}
		ps, ok = f.parseFormat(name, constant.StringVal(fo.cv), args[1:], fo.pos)
	} else {
		for i := range args {
			o := f.argOpd(&args[i], nil)
			if o.isBad(c) {
				ok = false
				continue
			}
			if i > 0 && (ff.line || !f.isString(o) && !f.isString(args[i-1].o)) {
				ps = append(ps, piece{text: " "})
			}
			ps = append(ps, piece{o: o, sp: plainSpec()})
		}
		if ff.line {
			ps = append(ps, piece{text: "\n"})
		}
	}
	if !ok {
		return c.badOpd(pos)
	}
	for _, p := range ps {
		if name == "Errorf" && p.o != nil && p.sp.verb == 'w' {
			return f.wrapError(ps, pos)
		}
	}
	if ff.dest == "__fmt_stdout" {
		if s, ok := f.allText(ps); ok {
			return f.writeConst(s, pos)
		}
	}
	n := len(c.d.Diags)
	r := f.blockExpr(pos, func() *opd {
		if ff.dest == intoList {
			for i := range ps {
				if p := &ps[i]; p.o != nil {
					p.o = f.early(p.o)
					p.sp.widthOp, p.sp.precOp = f.early(p.sp.widthOp), f.early(p.sp.precOp)
				}
			}
			list := into
			if list == nil {
				list = f.hidden("t", w)
			}
			f.fmtPieces(f.hidden("fmt."+name, f.preludeCall(pos, intoList, list)), ps, pos)
			if into != nil {
				return f.void(pos)
			}
			return f.moveOf(list)
		}
		sink := f.fmtSink(pos)
		f.fmtPieces(sink, ps, pos)
		if w == nil {
			return f.preludeCall(pos, ff.dest, f.moveOf(sink))
		}
		s := f.hidden("s", f.preludeCall(pos, "__fmt_string", f.moveOf(sink)))
		for _, m := range []string{"WriteString", "write_string", "Write"} {
			if h, _, _ := f.findMethod(w, m); h != nil {
				a := s
				if m == "Write" {
					a = f.conversion(&ast.ListType{Pos: pos, Elem: &ast.NamedType{Pos: pos, Name: "byte"}}, []arg{{o: s}}, pos)
				}
				return f.callMethod(w, m, []arg{{o: a}}, nil, pos)
			}
		}
		return f.bad(pos, "%s can't be written to: it has no method WriteString", f.describe(w))
	})
	if len(c.d.Diags) > n && r.x == nil {
		return c.badOpd(pos)
	}
	return r
}

// allText joins pieces that are all known at compile time.
func (f *fn) allText(ps []piece) (string, bool) {
	text := ""
	for _, p := range ps {
		s := p.text
		if p.o != nil {
			var ok bool
			if s, ok = f.constText(p.o, p.sp); !ok {
				return "", false
			}
		}
		text += s
	}
	return text, true
}

// writeConst prints fixed text without building it first.
func (f *fn) writeConst(s string, pos ast.Pos) *opd {
	c := f.c
	if s == "" {
		return f.void(pos)
	}
	p := &hir.Const{T: ht(c.U.Ref(c.tString), pos), V: s}
	pt := c.U.RawPtr(c.tByte)
	return f.preludeCall(pos, "rt_out_write", val(intr(pt, pos, hir.StrPtr, p), pt, pos), f.intOpd(int64(len(s)), pos))
}

func (f *fn) isString(o *opd) bool {
	return o.t == nil && o.ut == utString || o.t != nil && f.noRef0(o.t).Kind == types.String
}

// fmtPieces emits the sink calls, joining literal text.
func (f *fn) fmtPieces(sink *opd, ps []piece, pos ast.Pos) {
	text := ""
	for _, p := range ps {
		if p.o == nil {
			text += p.text
			continue
		}
		if s, ok := f.constText(p.o, p.sp); ok {
			text += s
			continue
		}
		f.fmtRaw(sink, text, pos)
		text = ""
		f.fmtValue(sink, p.o, p.sp, p.o.pos)
	}
	f.fmtRaw(sink, text, pos)
}

// constText formats constants whose text is obvious at compile time.
func (f *fn) constText(o *opd, sp *spec) (string, bool) {
	if o.cv == nil || !sp.plain() || sp.flags != 0 {
		return "", false
	}
	if o.t != nil && f.c.method(o.t, "String").obj != nil {
		return "", false
	}
	switch o.cv.Kind() {
	case constant.String:
		return constant.StringVal(o.cv), sp.verb == 'v' || sp.verb == 's'
	case constant.Bool:
		return o.cv.String(), sp.verb == 'v' || sp.verb == 't'
	case constant.Int:
		if o.t == nil && o.ut == utFloat || o.t != nil && !o.t.IsInt() || !fits(o.cv, f.typeOf(o)) {
			return "", false
		}
		return o.cv.ExactString(), sp.verb == 'v' || sp.verb == 'd'
	}
	return "", false
}

func (f *fn) parseFormat(name, s string, args []arg, pos ast.Pos) ([]piece, bool) {
	var ps []piece
	text := ""
	next := 0
	ok := true
	fail := func(format string, a ...any) { f.errf(pos, format, a...); ok = false }
	take := func(what string) *opd {
		if next >= len(args) {
			next++
			return nil
		}
		next++
		return args[next-1].o
	}
	for i := 0; i < len(s); {
		if s[i] != '%' {
			_, w := utf8.DecodeRuneInString(s[i:])
			text += s[i : i+w]
			i += w
			continue
		}
		i++
		sp := &spec{prec: -1}
		for ; i < len(s) && strings.IndexByte("-0+# ", s[i]) >= 0; i++ {
			sp.flags |= map[byte]int{'-': flagMinus, '0': flagZero, '+': flagPlus, '#': flagSharp, ' ': flagSpace}[s[i]]
		}
		num := func() (int, *opd) {
			if i < len(s) && s[i] == '*' {
				i++
				o := take("*")
				if o == nil || !f.noRef0(f.typeOf(o)).IsInt() {
					fail("%s: * needs an int argument", name)
					return 0, nil
				}
				return 0, o
			}
			n := 0
			for ; i < len(s) && s[i] >= '0' && s[i] <= '9' && n < 1e6; i++ {
				n = n*10 + int(s[i]-'0')
			}
			return n, nil
		}
		sp.width, sp.widthOp = num()
		if i < len(s) && s[i] == '.' {
			i++
			sp.prec, sp.precOp = num()
		}
		if i >= len(s) {
			fail("%s: the format ends inside a %% verb", name)
			break
		}
		sp.verb = s[i]
		i++
		if sp.verb == '%' {
			text += "%"
			continue
		}
		if strings.IndexByte("vdsqxXobctfeEgGpwTU", sp.verb) < 0 {
			fail("%s: unknown verb %%%c", name, sp.verb)
			continue
		}
		o := take("%")
		if o == nil {
			continue
		}
		if sp.verb == 'w' && name != "Errorf" {
			sp.verb = 'v'
		}
		if sp.verb == 'T' {
			text += f.c.ts(f.noRef0(f.typeOf(o)))
			continue
		}
		if text != "" {
			ps = append(ps, piece{text: text})
			text = ""
		}
		ps = append(ps, piece{o: o, sp: sp})
	}
	if text != "" {
		ps = append(ps, piece{text: text})
	}
	if ok && next != len(args) {
		fail("%s: the format has %s for %s", name, plural(next, "verb"), plural(len(args), "value"))
	}
	return ps, ok
}

func (f *fn) smallInt(n int, pos ast.Pos) *opd { return f.intOpd(int64(n), pos) }

func (f *fn) widthOf(sink *opd, sp *spec, pos ast.Pos) (w, p *opd) {
	if sp.starred {
		return sp.widthOp, sp.precOp
	}
	w, p = f.smallInt(sp.width, pos), f.smallInt(sp.prec, pos)
	star := func(o *opd, prec bool) *opd {
		o = f.noRef(o)
		if o.t != nil && o.t != f.c.tInt {
			o = val(&hir.Conv{T: ht(f.c.tInt, pos), X: f.toValue(o)}, f.c.tInt, pos)
		}
		s := *sink
		s.pos = pos
		is := val(f.boolConst(prec, pos), f.c.tBool, pos)
		return f.hidden("n", f.callMethod(&s, "star", []arg{{o: o}, {o: is}}, nil, pos))
	}
	if sp.widthOp != nil {
		w = star(sp.widthOp, false)
	}
	if sp.precOp != nil {
		p = star(sp.precOp, true)
	}
	return w, p
}

// fmtValue emits the sink call that prints one operand.
func (f *fn) fmtValue(sink *opd, o *opd, sp *spec, pos ast.Pos) {
	c := f.c
	if o.t == nil {
		x := f.toValue(o)
		if x.Type() == c.bad {
			return
		}
		if o.ut != utString {
			o = f.typed(o, x.Type())
		} else {
			o = &opd{cv: o.cv, t: c.tString, pos: o.pos, fparam: -1}
		}
	}
	for o.t.Kind == types.Ref {
		o = f.deref(o)
	}
	if c.isPrelude(o.t, "__Window") {
		o = f.windowList(o)
	}
	t := o.t
	if sp.verb == 'v' && sp.flags&flagPlus != 0 && (t.IsInt() || t.IsFloat()) {
		// Go's %+v names fields; it doesn't sign numbers.
		q := *sp
		q.flags &^= flagPlus
		sp = &q
	}
	wrong := func(need string) {
		f.errf(pos, "%%%c needs %s, not %s", sp.verb, need, f.describe(o))
	}
	w, p := f.widthOf(sink, sp, pos)
	flags := func(extra int) *opd { return f.smallInt(sp.flags|extra, pos) }
	str := func(s *opd) {
		s = f.asString(s)
		if sp.verb != 'q' && sp.width == 0 && sp.prec < 0 && sp.widthOp == nil && sp.precOp == nil {
			f.sinkCall(sink, "raw", pos, s)
			return
		}
		extra := 0
		if sp.verb == 'q' {
			extra = flagQuote
		}
		f.sinkCall(sink, "str", pos, s, w, p, flags(extra))
	}
	if t.Kind == types.List || t.Kind == types.Array {
		// Go takes a list of any byte type this way, String method or not.
		if t.Elem.Kind == types.Uint8 && strings.IndexByte("xXq", sp.verb) >= 0 && !c.hasStringer(t) {
			extra := 0
			switch sp.verb {
			case 'X':
				extra = flagUpper
			case 'q':
				extra = flagQuote
			}
			f.sinkCall(sink, "hex", pos, f.listWindow(o, pos), w, p, flags(extra))
			return
		}
		if f.verbPerElement(t, sp) {
			h := f.elemsFn(t, sp, pos)
			f.emit(&hir.ExprStmt{Pos: pos, X: f.callHIR(pos, h, f.use(sink, h.Params[0].Type, "the sink"), f.use(o, h.Params[1].Type, ""), f.toValue(w), f.toValue(p))})
			return
		}
	}
	// As in Go, %d of a type with a String method prints its fields; not where
	// one of them would give away an address, as in a key of crypto/aead.
	if sp.verb == 'v' || sp.verb == 's' || sp.verb == 'q' || sp.verb == 'd' && holdsAddress(t) {
		if s := f.stringer(o, pos); s != nil {
			str(s)
			return
		}
	}
	if c.isIface(t) {
		f.errf(pos, "%s can't be printed: it has no String method", c.ts(t))
		return
	}
	conv := func(to *types.Type) *opd {
		if o.cv != nil || o.t == to {
			if o.cv != nil && o.t != to {
				return val(&hir.Conv{T: ht(to, pos), X: f.toValue(o)}, to, pos)
			}
			return o
		}
		return val(&hir.Conv{T: ht(to, pos), X: f.toValue(o)}, to, pos)
	}
	switch {
	case t.Kind == types.Void && isUnit(o.x):
		// f.value of a variant that holds nothing.
		str(f.strOpd("()", pos))
	case t.Kind == types.Void || t.Kind == types.Never:
		f.errf(pos, "%s has no value to print", o.text())
	case t.Kind == types.String:
		if strings.IndexByte("vsq", sp.verb) < 0 {
			wrong(map[bool]string{true: "a number", false: "another type"}[strings.IndexByte("dxXobcfeEgG", sp.verb) >= 0])
			return
		}
		str(o)
	case t.Kind == types.Bool:
		if sp.verb != 'v' && sp.verb != 't' {
			wrong("another type")
			return
		}
		f.sinkCall(sink, "boolean", pos, conv(c.tBool), w, flags(0))
	case t.IsInt():
		base, extra := 10, 0
		switch sp.verb {
		case 'v', 'd':
		case 'x':
			base = 16
		case 'X':
			base, extra = 16, flagUpper
		case 'o':
			base = 8
		case 'b':
			base = 2
		case 'c', 'q':
			if sp.verb == 'q' {
				extra = flagQuote
			}
			f.sinkCall(sink, "rune", pos, conv(c.tRune), w, flags(extra))
			return
		case 'U':
			f.sinkCall(sink, "unicode", pos, conv(c.tUint), w, flags(0))
			return
		case 's':
			wrong("a string")
			return
		case 't':
			wrong("a bool")
			return
		default:
			wrong("a float")
			return
		}
		m, to := "int", c.tInt
		if !t.IsSigned() {
			m, to = "uint", c.tUint
		}
		f.sinkCall(sink, m, pos, conv(to), f.smallInt(base, pos), w, p, flags(extra))
	case t.IsFloat():
		verb := sp.verb
		switch verb {
		case 'v':
			verb = 'g'
		case 'f', 'e', 'g':
		case 'E', 'G':
			f.errf(pos, "%%%c isn't supported yet; use %%%c", verb, verb+32)
			return
		case 'd', 'x', 'X', 'o', 'b', 'c':
			wrong("an integer")
			return
		default:
			wrong("another type")
			return
		}
		f.sinkCall(sink, "float", pos, conv(c.tF64), konst(constant.MakeInt64(int64(verb)), utNone, c.tByte, pos), f.smallInt(t.Bits(), pos), w, p, flags(0))
	case t.Kind == types.RawPtr:
		x := &hir.Conv{T: ht(c.tUint, pos), X: f.toValue(o)}
		f.sinkCall(sink, "uint", pos, val(x, c.tUint, pos), f.smallInt(16, pos), w, p, flags(flagSharp))
	case sp.verb == 'p' && t.Kind == types.Box:
		pt := c.U.RawPtr(t.Elem)
		x := &hir.Conv{T: ht(c.tUint, pos), X: intr(pt, pos, hir.PtrOfPlace, f.borrow(f.deref(o), false))}
		f.sinkCall(sink, "uint", pos, val(x, c.tUint, pos), f.smallInt(16, pos), w, p, flags(flagSharp))
	case t.Kind == types.Box || c.isPrelude(t, "Shared"):
		f.fmtValue(sink, f.deref(o), sp, pos)
	case sp.verb != 'v' && !(sp.verb == 'd' || sp.verb == 's'):
		wrong("another type")
	case !sp.plain():
		s := f.format(plainSpec(), o, pos)
		if !s.isBad(c) {
			str(s)
		}
	default:
		h := f.fmtFn(t, pos)
		f.emit(&hir.ExprStmt{Pos: pos, X: f.callHIR(pos, h, f.use(sink, h.Params[0].Type, "the sink"), f.use(o, h.Params[1].Type, ""), f.intConst(int64(sp.flags), pos))})
	}
}

func (c *checker) hasStringer(t *types.Type) bool {
	return c.isPrelude(t, "error") || c.method(t, "String").obj != nil || c.method(t, "Error").obj != nil
}

// verbPerElement reports whether, as in Go, the verb of a list or array is for
// each of its elements. A plain %v or %s is left to fmtFn.
func (f *fn) verbPerElement(t *types.Type, sp *spec) bool {
	c := f.c
	if sp.plain() && (sp.verb == 'v' || sp.verb == 's') || c.hasStringer(t) {
		return false
	}
	for t.Kind == types.List || t.Kind == types.Array || t.Kind == types.Ref || t.Kind == types.Box {
		t = t.Elem
	}
	verbs := ""
	switch {
	case t.Kind == types.String:
		verbs = "vsq"
	case t.Kind == types.Bool:
		verbs = "vt"
	case t.IsInt():
		verbs = "vdxXobcUq"
	case t.IsFloat():
		verbs = "vfeg"
	}
	if c.hasStringer(t) {
		// The verbs for numbers and bools still print the value itself. Go's %x
		// prints the text in hex, which isn't supported.
		verbs = "vsq" + strings.Map(func(r rune) rune {
			if strings.ContainsRune("vqxX", r) {
				return -1
			}
			return r
		}, verbs)
	}
	return strings.IndexByte(verbs, sp.verb) >= 0
}

// listWindow is a list or array as a &[]T.
func (f *fn) listWindow(o *opd, pos ast.Pos) *opd {
	if o.window {
		return o
	}
	p := f.asPlace(o)
	w := &hir.Window{Place: p.x}
	w.T = ht(f.c.U.Ref(f.c.U.List(o.t.Elem)), pos)
	r := val(w, w.Ty, pos)
	r.window, r.src = true, p
	return r
}

// elemsFn is the generated printer of a list whose elements each get the verb:
// fmtx$T(f mut __Fmt, v T, width int, prec int).
func (f *fn) elemsFn(t *types.Type, sp *spec, pos ast.Pos) *hir.Func {
	c := f.c
	sinkT := c.preludeType(pos, "__Fmt")
	name := fmt.Sprintf("fmt%c%d", sp.verb, sp.flags)
	return c.generated(name, t, []*types.Type{c.U.RefMut(sinkT), c.readParam(t), c.tInt, c.tInt}, c.tVoid, pos, func(g *fn, ps []*opd) hir.Expr {
		sink, v := ps[0], ps[1]
		each := &spec{verb: sp.verb, flags: sp.flags, widthOp: ps[2], precOp: ps[3], starred: true}
		g.fmtRaw(sink, "[", pos)
		n := g.lenOf(v, pos)
		if n.cv == nil {
			n = g.hidden("n", n)
		}
		g.count_(n, pos, func(i *opd) {
			g.spaceAfterFirst(sink, i, pos)
			g.fmtValue(sink, g.elem(v, g.take(i, ""), true, pos), each, pos)
		})
		g.fmtRaw(sink, "]", pos)
		return nil
	})
}

// spaceAfterFirst writes a space unless i is 0.
func (f *fn) spaceAfterFirst(sink, i *opd, pos ast.Pos) {
	b := f.block(func() { f.fmtRaw(sink, " ", pos) })
	f.emit(&hir.IfStmt{Cond: &hir.Binary{T: ht(f.c.tBool, pos), Op: ">", X: f.take(i, ""), Y: f.intConst(0, pos)}, Then: b})
}

// holdsAddress reports whether t is a struct with a rawptr field, which only
// the standard library declares.
func holdsAddress(t *types.Type) bool {
	if t.Kind != types.Struct || t.Named.Iface {
		return false
	}
	for _, field := range t.Named.Fields {
		if field.Type.Kind == types.RawPtr {
			return true
		}
	}
	return false
}

// stringer is the text of an error, or of a type with a String method.
func (f *fn) stringer(o *opd, pos ast.Pos) *opd {
	c := f.c
	if c.isPrelude(o.t, "error") {
		return f.callMethod(o, "message", nil, nil, pos)
	}
	for _, name := range []string{"String", "Error"} {
		h, recv := c.method(o.t, name), o
		if h.obj == nil {
			if h, recv = f.promotedMethod(o, name); h == nil {
				continue
			}
		}
		if h.obj == nil || len(h.obj.params) > 0 || h.obj.d.Recv.Mode != ast.ModeBorrow {
			continue
		}
		in := c.instantiate(h.obj, h.env, pos)
		if f.noRef0(in.result).Kind != types.String {
			continue
		}
		return f.callFunc(h.obj, h.env, recv, nil, nil, nil, pos)
	}
	return nil
}

// format is Sprintf of one value.
func (f *fn) format(sp *spec, o *opd, pos ast.Pos) *opd {
	n := len(f.c.d.Diags)
	r := f.blockExpr(pos, func() *opd {
		s := f.fmtSink(pos)
		f.fmtValue(s, o, sp, pos)
		return f.preludeCall(pos, "__fmt_string", f.moveOf(s))
	})
	if len(f.c.d.Diags) > n {
		return f.c.badOpd(pos)
	}
	return r
}

// fmtFn is the generated printer of a compound type:
// fmt$T(f mut __Fmt, v T, flags int).
func (f *fn) fmtFn(t *types.Type, pos ast.Pos) *hir.Func {
	c := f.c
	sinkT := c.preludeType(pos, "__Fmt")
	return c.generated("fmt", t, []*types.Type{c.U.RefMut(sinkT), c.readParam(t), c.tInt}, c.tVoid, pos, func(g *fn, ps []*opd) hir.Expr {
		sink, v, flags := ps[0], ps[1], ps[2]
		inner := &spec{verb: 'v', prec: -1}
		part := func(o *opd) {
			for o.t.Kind == types.Ref || o.t.Kind == types.Box || c.isPrelude(o.t, "Shared") {
				o = g.deref(o)
			}
			t := o.t
			compound := t.Kind == types.List || t.Kind == types.Array || t.Kind == types.Tuple || t.Kind == types.Struct || t.Kind == types.Enum
			if compound && !c.isIface(t) && g.stringer(o, pos) == nil {
				h := g.fmtFn(t, pos)
				g.emit(&hir.ExprStmt{Pos: pos, X: g.callHIR(pos, h, g.use(sink, h.Params[0].Type, ""), g.use(o, h.Params[1].Type, ""), g.toValue(flags))})
				return
			}
			g.fmtValue(sink, o, inner, pos)
		}
		raw := func(s string) { g.fmtRaw(sink, s, pos) }
		sepIf := func(i *opd) { g.spaceAfterFirst(sink, i, pos) }
		switch {
		case t.Kind == types.List || t.Kind == types.Array:
			raw("[")
			n := g.lenOf(v, pos)
			if n.cv == nil {
				n = g.hidden("n", n)
			}
			g.count_(n, pos, func(i *opd) {
				sepIf(i)
				part(g.elem(v, g.take(i, ""), true, pos))
			})
			raw("]")
		case t.Kind == types.Tuple:
			raw("(")
			for i := range t.Elems {
				if i > 0 {
					raw(", ")
				}
				part(g.field(v, i))
			}
			raw(")")
		case c.isPrelude(t, "Map"):
			raw("map[")
			first := g.hidden("n", g.intOpd(0, pos))
			g.bindHidden("$m", v)
			g.push()
			key, value := "$k", "$v"
			g.stmt(&ast.RangeStmt{Pos: pos, Key: key, Value: value, X: &ast.Ident{Pos: pos, Name: "$m"}, Body: &ast.Block{Pos: pos, Stmts: []ast.Stmt{&hook{func(g2 *fn) {
				sepIf(first)
				part(g2.varOpd(g2.lookupVar(key, pos), pos))
				raw(":")
				part(g2.varOpd(g2.lookupVar(value, pos), pos))
				g2.emit(g2.incr(first, 1))
			}}}}})
			g.scope = g.scope.up
			raw("]")
		case t.Kind == types.Struct:
			o := origin(t)
			if o != nil && o.pkg == c.prelude && o.d.Name != "__Fmt" {
				raw(c.ts(t))
				break
			}
			raw("{")
			for i, fd := range t.Named.Fields {
				if i > 0 {
					raw(" ")
				}
				b := g.block(func() { raw(fd.Name + ":") })
				g.emit(&hir.IfStmt{Cond: &hir.Binary{T: ht(c.tBool, pos), Op: "!=", X: &hir.Binary{T: ht(c.tInt, pos), Op: "&", X: g.toValue(flags), Y: g.intConst(flagPlus, pos)}, Y: g.intConst(0, pos)}, Then: b})
				part(g.field(v, i))
			}
			raw("}")
		case t.Kind == types.Enum:
			m := &hir.Match{T: ht(c.tVoid, pos), X: v.x, Exhaustive: true}
			for i, vr := range t.Named.Variants {
				p, xs := g.variantParts(t, i, pos, true)
				b := g.block(func() {
					if len(xs) == 0 {
						raw(vr.Name)
						return
					}
					raw(vr.Name + "(")
					for j, x := range xs {
						if j > 0 {
							raw(", ")
						}
						part(x)
					}
					raw(")")
				})
				m.Arms = append(m.Arms, &hir.Arm{Pat: p, Body: g.stmtsExpr(b, false, pos)})
			}
			g.emit(&hir.ExprStmt{X: m, Pos: pos})
		default:
			raw(c.ts(t))
		}
		return nil
	})
}

// hook is a compiler-made statement: code that emits HIR in place.
type hook struct{ run func(f *fn) }

func (h *hook) Position() ast.Pos { return ast.Pos{} }

// isUnit reports whether x is the empty tuple itself, not a call that
// returns nothing.
func isUnit(x hir.Expr) bool {
	b, ok := x.(*hir.BlockExpr)
	return ok && b.Value == nil && len(b.Block.Stmts) == 0
}

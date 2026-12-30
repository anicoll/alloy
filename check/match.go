package check

import (
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// matchSrc says what the pattern looks at.
type matchSrc struct {
	move   bool   // a value whose parts bindings can take
	static bool   // the subject's type is chosen by the instance: see typeMatcher
	ro     string // for a place: why it can't be changed, "" if it can
	up     func()
	// The local that owns the place, which move(..) could take apart.
	whole string
}

// subject checks the X of a match.
func (f *fn) subject(e ast.Expr, pats []ast.Pattern) (hir.Expr, *types.Type, matchSrc) {
	c := f.c
	static := f.fieldsValue(e)
	o := f.expr(e, nil)
	if o.isBad(c) {
		return nil, c.bad, matchSrc{}
	}
	if o.cv != nil {
		return f.toValue(o), f.typeOf(o), matchSrc{move: true, static: static}
	}
	// A type that the instance chose can be the empty tuple, which the type
	// patterns then branch on like any other.
	if o.t.Kind == types.Void && (static || f.typeArg(o.t)) {
		return o.x, o.t, matchSrc{move: true, static: true}
	}
	if o.t.Kind == types.Void || o.t.Kind == types.Never {
		f.errf(o.pos, "%s has no value to match", o.text())
		return nil, c.bad, matchSrc{}
	}
	look := false
	for _, p := range pats {
		switch p.(type) {
		case *ast.BindPat, *ast.WildPat:
		default:
			look = true
		}
	}
	o = f.noRef(o)
	static = static || f.typeArg(o.t)
	for (o.place || c.isPrelude(o.t, "Shared")) && look && f.canDeref(o.t) && !f.namesBox(pats, o.t) {
		o = f.deref(o)
	}
	if !o.place {
		return o.x, o.t, matchSrc{move: true, static: static}
	}
	src := matchSrc{ro: o.ro, up: o.up, static: static}
	if o.v != nil && o.v.owned && !o.v.byRef && !f.isCapture(o.v) {
		src.whole = o.name
	}
	return o.x, o.t, src
}

// typeArg reports whether t is what a type parameter of the function stands
// for. An interface parameter doesn't count: it is written as its interface.
func (f *fn) typeArg(t *types.Type) bool {
	for name, a := range f.env {
		if a == t && !strings.HasPrefix(name, "$") {
			return true
		}
	}
	return false
}

// namesBox reports whether one of pats names the box type t, as in w *W: then
// it is the box that is matched, not what it holds.
func (f *fn) namesBox(pats []ast.Pattern, t *types.Type) bool {
	if t.Kind != types.Box {
		return false
	}
	for _, p := range pats {
		alts := []ast.Pattern{p}
		if o, ok := p.(*ast.OrPat); ok {
			alts = o.Alts
		}
		for _, a := range alts {
			te, _ := f.typePattern(a)
			if b, ok := te.(*ast.BoxType); ok && f.c.resolve(&f.tscope, b) == t {
				return true
			}
		}
	}
	return false
}

func (f *fn) match(e *ast.Match, want *types.Type, stmt bool) *opd {
	return f.blockExpr(e.Pos, func() *opd { return f.matchExpr(e, want, stmt) })
}

func (f *fn) matchExpr(e *ast.Match, want *types.Type, stmt bool) *opd {
	c := f.c
	var pats []ast.Pattern
	for _, a := range e.Arms {
		pats = append(pats, a.Pat)
	}
	x, t, src := f.subject(e.X, pats)
	m := &hir.Match{X: x, ByMove: src.move, Exhaustive: true}
	tm := f.typeMatcher(x, t, src, pats)
	n := len(e.Arms)
	vals := make([]*opd, n)
	bad := t == c.bad
	hint := want
	arm := func(i int) {
		a := e.Arms[i]
		h := &hir.Arm{}
		deps := len(f.deps)
		if tm != nil {
			tm.arms[i].when = a.Guard != nil
		}
		if tm != nil && !tm.static && a.Guard != nil {
			tm.guard(i, a.Pat, a.Guard)
		}
		f.push()
		if t == c.bad {
			f.bindAll(a.Pat)
		} else if tm != nil {
			h.Pat = tm.pattern(i, a.Pat)
			bad = bad || tm.bad
		} else {
			h.Pat = f.pattern(a.Pat, t, src)
			bad = bad || h.Pat == nil
		}
		if tm != nil && tm.arms[i].unchecked {
			f.skipped(a.Guard, a.Body)
			vals[i] = val(f.never(a.Body.Position()), c.tNever, a.Body.Position())
			f.pop()
			m.Arms[i] = h
			return
		}
		if a.Guard != nil && (tm == nil || tm.static) {
			if g := f.cond(a.Guard, "a guard"); !g.isBad(c) {
				h.Guard = f.toValue(g)
			}
		}
		vals[i] = f.armBody(a.Body, hint, stmt)
		bad = bad || vals[i].isBad(c)
		f.pop()
		if tm != nil && tm.arms[i].dead { // what it uses need not exist
			f.deps = f.deps[:deps]
		}
		m.Arms[i] = h
	}
	m.Arms = make([]*hir.Arm, n)
	// Arms like None and Err(..) need to know the type the others have.
	var later []int
	for i, a := range e.Arms {
		if want == nil && !stmt && f.isVariantName(a.Body) {
			later = append(later, i)
			continue
		}
		arm(i)
	}
	if len(later) > 0 {
		hint = f.commonType(vals)
		for _, i := range later {
			arm(i)
		}
	}
	if tm != nil && !bad {
		if !tm.exhaustive() {
			f.notTaken(tm, e.Pos)
			bad = true
		}
	} else if t != c.bad && !bad {
		if w := c.missing(m.Arms, t); w != "" {
			f.errf(e.Pos, "match is not exhaustive: %s is not handled", w).Help = "add an arm for it, or _ => .. for everything else"
			bad = true
		}
	}
	if bad {
		return c.badOpd(e.Pos)
	}
	res := c.tNever
	if stmt {
		for _, v := range vals {
			if v.t.Kind != types.Never {
				res = c.tVoid
			}
		}
	} else {
		if res = f.commonType(vals); res == nil {
			res = c.tNever
		}
		if want != nil && want.Kind != types.Ref && res.Kind != types.Never && res.Kind != types.Void {
			res = want
		} else if want != nil && want.Kind == types.Ref && res == want.Elem && f.allBorrowable(vals) {
			res = want
		}
	}
	r := val(m, res, e.Pos)
	if !stmt && res.Kind == types.Void {
		r.noValue = f.valueless(e, vals)
	}
	for i, v := range vals {
		body := v.x
		if !stmt && res.Kind != types.Void && res.Kind != types.Never {
			body = f.use(v, res, "the value of this arm")
			if body.Type() == c.bad {
				return c.badOpd(e.Pos)
			}
			r.borrows = r.borrows || v.borrows
		} else if v.cv != nil {
			body = f.void(e.Pos).x
		} else if v.place {
			body = f.bindValue(v)
		}
		m.Arms[i].Body = body
	}
	m.T = ht(res, e.Pos)
	if tm != nil {
		tm.finish(m)
	}
	return r
}

// notTaken reports a match on types that no arm of which takes the subject.
// For a type that the instance chose, the error is at the call that chose it.
func (f *fn) notTaken(tm *typeMatch, pos ast.Pos) {
	c := f.c
	from := c.from
	switch {
	case !tm.static:
		f.errf(pos, "match is not exhaustive: %s can hold a value of another type", an(c.ts(tm.t))).Help = "add an arm _ => .. for everything else"
	case from == nil:
		f.errf(pos, "match is not exhaustive: no arm takes %s", an(c.ts(tm.t))).Help = "add an arm for it, or _ => .. for everything else"
	default:
		what := "no arm takes " + an(c.ts(tm.t))
		if from.field != "" {
			what = "field " + from.field + " is " + an(c.ts(tm.t)) + ", which no arm takes"
		}
		if from.call != "" {
			what = from.call + ": " + what
		}
		d := f.errf(from.pos, "%s", what)
		// The call says where; the instance it led to would only repeat it.
		d.Msg, d.Help = what, "the match is at "+pos.String()
	}
}

func (f *fn) armBody(e ast.Expr, hint *types.Type, stmt bool) *opd {
	switch b := e.(type) {
	case *ast.BlockExpr:
		if hint != nil && hint.Kind == types.Ref {
			// Borrowing inside the block would borrow a temporary that dies with
			// it; the match's result is borrowed instead.
			hint = nil
		}
		o, _ := f.valueBlock(b.Block, hint, stmt)
		if o.x == nil && o.cv == nil {
			o.x = f.never(b.Pos)
		}
		return o
	case *ast.StmtExpr:
		return f.stmtExpr(b)
	}
	if stmt {
		return f.stmtExpr(&ast.StmtExpr{Pos: e.Position(), Stmt: &ast.ExprStmt{X: e}})
	}
	return f.expr(e, hint)
}

// commonType picks the type a match has from its arms, nil if every arm
// leaves the function or loop.
func (f *fn) commonType(vals []*opd) *types.Type {
	c := f.c
	var t *types.Type
	var ut *opd
	owned := false
	for _, v := range vals {
		if v == nil || v.isBad(c) || v.t != nil && v.t.Kind == types.Never {
			continue
		}
		if v.t == nil {
			if ut == nil || v.ut > ut.ut {
				ut = v
			}
			continue
		}
		vt := v.t
		if v.place && !c.isCopy(vt) && vt.Kind != types.Ref {
			if v.v == nil || !v.v.owned || v.v.byRef {
				vt = c.U.Ref(vt)
			}
		} else if vt.Kind == types.Ref && c.isCopy(vt.Elem) {
			vt = vt.Elem
		}
		if vt.Kind != types.Ref && !v.place && v.cv == nil {
			owned = true
		}
		switch {
		case t == nil:
			t = vt
		case t.Kind == types.Ref && t.Elem == vt && owned:
			t = vt
		case vt.Kind == types.Ref && vt.Elem == t && !owned:
			t = vt
		case vt.Kind == types.Void:
			t = vt
		}
	}
	if t == nil && ut != nil {
		return f.typeOf(ut)
	}
	return t
}

func (f *fn) allBorrowable(vals []*opd) bool {
	for _, v := range vals {
		if v.t != nil && v.t.Kind != types.Never && v.t.Kind != types.Ref && (!v.place || f.c.isCopy(v.t)) {
			return false
		}
	}
	return true
}

func (f *fn) ifPattern(s *ast.IfStmt) bool {
	// term stays true for a then block that isn't checked: it can't run.
	term, elseTerm := true, false
	var els hir.Expr = f.void(s.Pos).x
	if s.Else != nil {
		b := f.block(func() { elseTerm = f.stmt(s.Else) })
		els = f.stmtsExpr(b, elseTerm, s.Pos)
	}
	f.matchPattern(s.Pat, s.X, s.Pos, func() hir.Expr {
		b, t := f.stmtBlock(s.Then)
		term = t
		return f.stmtsExpr(b, t, s.Pos)
	}, els)
	return term && elseTerm
}

// matchPattern emits a match with one pattern and an else arm.
func (f *fn) matchPattern(p ast.Pattern, x ast.Expr, pos ast.Pos, then func() hir.Expr, els hir.Expr) {
	c := f.c
	sx, t, src := f.subject(x, []ast.Pattern{p})
	if tm := f.typeMatcher(sx, t, src, []ast.Pattern{p}); tm != nil {
		f.emit(&hir.BlockStmt{Block: f.block(func() { tm.single(p, pos, then, els) })})
		return
	}
	f.push()
	var hp hir.Pat
	if t == c.bad {
		f.bindAll(p)
	} else {
		hp = f.pattern(p, t, src)
	}
	body := then()
	f.pop()
	if hp == nil {
		return
	}
	mt := c.tVoid
	if body.Type().Kind == types.Never && els.Type().Kind == types.Never {
		mt = c.tNever
	}
	m := &hir.Match{T: ht(mt, pos), X: sx, ByMove: src.move, Exhaustive: true, Arms: []*hir.Arm{{Pat: hp, Body: body}}}
	if c.missing(m.Arms, t) != "" {
		m.Arms = append(m.Arms, &hir.Arm{Pat: &hir.WildPat{}, Body: els})
	}
	f.emit(&hir.ExprStmt{X: m, Pos: pos})
}

// bindAll declares the names of a pattern after an error.
func (f *fn) bindAll(p ast.Pattern) {
	switch p := p.(type) {
	case *ast.BindPat:
		f.declare(p.Name, f.c.bad, p.Pos)
	case *ast.VariantPat:
		for _, a := range p.Args {
			f.bindAll(a)
		}
	case *ast.TuplePat:
		for _, a := range p.Elems {
			f.bindAll(a)
		}
	case *ast.OrPat:
		for _, a := range p.Alts {
			f.bindAll(a)
		}
	case *ast.TypePat:
		f.bindAll(p.Bind)
	case *ast.StructPat:
		for _, a := range p.Fields {
			f.bindAll(a.Pat)
		}
	}
}

func enumBelow(t *types.Type) *types.Type {
	for t.Kind == types.Ref || t.Kind == types.Box {
		t = t.Elem
	}
	if t.Kind == types.Enum {
		return t
	}
	return nil
}

// pattern checks a pattern against a type and declares its names. It returns
// nil after an error.
func (f *fn) pattern(p ast.Pattern, t *types.Type, src matchSrc) hir.Pat {
	c := f.c
	fail := func(format string, args ...any) hir.Pat {
		f.errf(p.Position(), format, args...)
		f.quietly(func() { f.bindAll(p) })
		return nil
	}
	if t == c.bad {
		f.bindAll(p)
		return nil
	}
	b, isBind := p.(*ast.BindPat)
	if isBind {
		if en := enumBelow(t); en != nil {
			if i := variantIndex(en, b.Name); i >= 0 {
				return f.pattern(&ast.VariantPat{Pos: b.Pos, Name: b.Name}, t, src)
			}
			if exported(b.Name) {
				return fail("%s has no variant %s", c.ts(en), b.Name)
			}
		} else if c.preludeVariant(b.Name) != nil {
			return fail("pattern %s can't match %s", b.Name, an(c.ts(f.noRef0(t))))
		}
		if o := f.lookupConst(b.Name); o != nil {
			return f.pattern(&ast.LitPat{Pos: b.Pos, X: &ast.Ident{Pos: b.Pos, Name: b.Name}}, t, src)
		}
		if f.pkg != nil && !f.hasVar(b.Name) {
			if _, ok := f.pkg.objs[b.Name].(*constObj); ok {
				return f.pattern(&ast.LitPat{Pos: b.Pos, X: &ast.Ident{Pos: b.Pos, Name: b.Name}}, t, src)
			}
		}
		return f.bindPattern(b, t, src)
	}
	if _, wild := p.(*ast.WildPat); wild {
		return &hir.WildPat{}
	}
	if or, ok := p.(*ast.OrPat); ok {
		h := &hir.OrPat{}
		n := len(f.scope.order)
		for _, a := range or.Alts {
			x := f.pattern(a, t, src)
			if x == nil {
				return nil
			}
			h.Alts = append(h.Alts, x)
		}
		if len(f.scope.order) > n {
			return fail("the alternatives of a | b can't bind names")
		}
		return h
	}
	if t.Kind == types.Ref || t.Kind == types.Box {
		in := matchSrc{ro: src.ro, up: src.up, whole: src.whole}
		if t.Kind == types.Ref && !t.Mut {
			in = matchSrc{ro: "it's a read-only borrow"}
		}
		x := f.pattern(p, t.Elem, in)
		if x == nil {
			return nil
		}
		return &hir.DerefPat{X: x}
	}
	switch p := p.(type) {
	case *ast.LitPat:
		o := f.expr(p.X, t)
		if o.isBad(c) {
			return nil
		}
		if o.cv == nil {
			return fail("a pattern must be a constant, a variant or a name")
		}
		want := t
		if t.Kind == types.String {
			want = c.U.Ref(t)
		} else if !t.IsNumber() && t.Kind != types.Bool || o.t == nil && !f.representable(o, t) || o.t != nil && o.t != t {
			return fail("mismatched types: pattern %s can't match %s", exprString(p.X), an(c.ts(t)))
		}
		k, ok := f.constExpr(o, want).(*hir.Const)
		if !ok {
			return nil
		}
		h := &hir.ConstPat{Value: k}
		if t.Kind == types.String {
			eq := f.preludeCall(p.Pos, "__str_eq", f.strOpd("", p.Pos), f.strOpd("", p.Pos))
			if eq.isBad(c) {
				return nil
			}
			h.Eq = eq.x.(*hir.Call).Fn
		}
		return h
	case *ast.TuplePat:
		if t.Kind != types.Tuple {
			return fail("a tuple pattern can't match %s", an(c.ts(t)))
		}
		if len(p.Elems) != len(t.Elems) {
			return fail("%s in the pattern, but the tuple has %d", plural(len(p.Elems), "part"), len(t.Elems))
		}
		h := &hir.TuplePat{}
		for i, e := range p.Elems {
			x := f.pattern(e, t.Elems[i], src)
			if x == nil {
				return nil
			}
			h.Args = append(h.Args, x)
		}
		return h
	case *ast.StructPat:
		parts, why := f.structParts(p, t)
		if why != "" {
			return fail("%s", why)
		}
		h := &hir.TuplePat{}
		for i, e := range parts {
			if e == nil {
				h.Args = append(h.Args, &hir.WildPat{})
				continue
			}
			x := f.pattern(e, t.Named.Fields[i].Type, src)
			if x == nil {
				return nil
			}
			h.Args = append(h.Args, x)
		}
		if t.Named.DropFn != "" && movesOut(h) {
			return fail("%s has a drop method, so a pattern can't take its fields out", c.ts(t))
		}
		return h
	case *ast.TypePat:
		return fail("%s", f.notIface(t))
	case *ast.VariantPat:
		if t.Kind != types.Enum {
			r := fail("pattern %s can't match %s", p.Name, an(c.ts(t)))
			if c.isPrelude(t, "Shared") {
				f.c.d.Diags[len(f.c.d.Diags)-1].Help = "match on x.get() instead"
			}
			return r
		}
		if nt, ok := p.Enum.(*ast.NamedType); ok {
			to, _ := c.lookupType(&f.tscope, nt, true).(*typeObj)
			if to == nil || origin(t) != to {
				return fail("%s.%s can't match %s", typeString(nt), p.Name, an(c.ts(t)))
			}
		}
		i := variantIndex(t, p.Name)
		c.noteVariant(t, i, p.Pos)
		if i < 0 {
			return fail("%s has no variant %s", c.ts(t), p.Name)
		}
		vt := t.Named.Variants[i].Types
		args := p.Args
		if f.voidPayload(t, i) && len(args) == 1 {
			if b, ok := args[0].(*ast.BindPat); ok {
				f.declare(b.Name, c.tVoid, b.Pos).noUse = true
			}
			args = nil
		}
		if len(args) != len(vt) {
			if len(args) == 0 {
				return fail("%s holds %s: write %s(%s)", p.Name, plural(len(vt), "value"), p.Name, strings.TrimSuffix(strings.Repeat("_, ", len(vt)), ", "))
			}
			return fail("%s holds %s, the pattern has %d", p.Name, plural(len(vt), "value"), len(args))
		}
		h := &hir.VariantPat{Type: t, Variant: i}
		for j, a := range args {
			x := f.pattern(a, vt[j], src)
			if x == nil {
				for _, r := range args[j+1:] {
					f.bindAll(r)
				}
				return nil
			}
			h.Args = append(h.Args, x)
		}
		return h
	}
	return fail("unexpected pattern")
}

func (f *fn) bindPattern(b *ast.BindPat, t *types.Type, src matchSrc) hir.Pat {
	c := f.c
	if f.scope.vars[b.Name] != nil {
		f.errf(b.Pos, "%s is bound twice in this pattern", b.Name)
		return nil
	}
	h := &hir.BindPat{Mode: hir.BindCopy}
	v := f.declare(b.Name, t, b.Pos)
	v.noUse = true
	v.whole = src.whole
	h.Local = v.local
	set := func(t *types.Type, m hir.BindMode) {
		v.t, v.local.Type, h.Mode = t, t, m
	}
	need := f.info.mutBind[b]
	up := func() {
		f.info.mutBind[b] = true
		f.info.again = true
		if src.up != nil {
			src.up()
		}
	}
	if need && !src.move && src.ro == "" && src.up != nil {
		src.up() // on every pass: a closure notes afresh what it changes
	}
	switch {
	case src.move:
		if !c.isCopy(t) {
			h.Mode = hir.BindMove
		}
	case t.Kind == types.Ref && t.Mut:
		// Look through a &mut stored in the matched place.
		if need && src.ro == "" {
			set(t, hir.BindRefMut)
		} else {
			set(c.U.Ref(t.Elem), hir.BindRef)
			if src.ro == "" {
				v.up = up
			}
		}
		return &hir.DerefPat{X: h}
	case c.isCopy(t) && !need:
		if src.ro == "" {
			v.up = up
		} else {
			v.ro = "it is part of what is matched, and " + src.ro
		}
	case need:
		set(c.U.RefMut(t), hir.BindRefMut)
	default:
		set(c.U.Ref(t), hir.BindRef)
		if src.ro == "" {
			v.up = up
		}
	}
	return h
}

// ---- exhaustiveness ----

// missing returns an example of a value no arm handles, or "".
func (c *checker) missing(arms []*hir.Arm, t *types.Type) string {
	var rows [][]hir.Pat
	for _, a := range arms {
		if a.Guard == nil {
			rows = append(rows, []hir.Pat{a.Pat})
		}
	}
	w := c.witness(rows, []*types.Type{t})
	if w == nil {
		return ""
	}
	return w[0]
}

// witness finds values for the columns that no row matches (Maranget's
// algorithm), or nil if every value is matched.
func (c *checker) witness(rows [][]hir.Pat, ts []*types.Type) []string {
	if len(ts) == 0 {
		if len(rows) == 0 {
			return []string{}
		}
		return nil
	}
	t := ts[0]
	for t.Kind == types.Ref || t.Kind == types.Box {
		t = t.Elem
	}
	var flat [][]hir.Pat
	wild := true
	var expand func(p hir.Pat, rest []hir.Pat)
	expand = func(p hir.Pat, rest []hir.Pat) {
		switch p := p.(type) {
		case *hir.DerefPat:
			expand(p.X, rest)
		case *hir.OrPat:
			for _, a := range p.Alts {
				expand(a, rest)
			}
		case *hir.BindPat, *hir.WildPat:
			flat = append(flat, append([]hir.Pat{nil}, rest...))
		default:
			wild = false
			flat = append(flat, append([]hir.Pat{p}, rest...))
		}
	}
	for _, r := range rows {
		expand(r[0], r[1:])
	}
	// special keeps the rows that match constructor k with n arguments.
	special := func(n int, args func(p hir.Pat) ([]hir.Pat, bool)) [][]hir.Pat {
		var out [][]hir.Pat
		for _, r := range flat {
			if r[0] == nil {
				ws := make([]hir.Pat, n)
				for i := range ws {
					ws[i] = &hir.WildPat{}
				}
				out = append(out, append(ws, r[1:]...))
			} else if as, ok := args(r[0]); ok {
				out = append(out, append(append([]hir.Pat{}, as...), r[1:]...))
			}
		}
		return out
	}
	rest := ts[1:]
	if wild {
		var rs [][]hir.Pat
		for _, r := range flat {
			rs = append(rs, r[1:])
		}
		if w := c.witness(rs, rest); w != nil {
			return append([]string{"_"}, w...)
		}
		return nil
	}
	try := func(name string, sub []*types.Type, args func(p hir.Pat) ([]hir.Pat, bool)) []string {
		w := c.witness(special(len(sub), args), append(append([]*types.Type{}, sub...), rest...))
		if w == nil {
			return nil
		}
		s := name
		if args := strings.Join(w[:len(sub)], ", "); t.Kind == types.Struct {
			s += "{" + args + "}"
		} else if len(sub) > 0 {
			s += "(" + args + ")"
		}
		return append([]string{s}, w[len(sub):]...)
	}
	switch t.Kind {
	case types.Enum:
		for i, v := range t.Named.Variants {
			if w := try(v.Name, v.Types, func(p hir.Pat) ([]hir.Pat, bool) {
				vp, ok := p.(*hir.VariantPat)
				if !ok || vp.Variant != i {
					return nil, false
				}
				return vp.Args, true
			}); w != nil {
				return w
			}
		}
		return nil
	case types.Struct:
		var fts []*types.Type
		for _, fd := range t.Named.Fields {
			fts = append(fts, fd.Type)
		}
		return try(c.ts(t), fts, func(p hir.Pat) ([]hir.Pat, bool) { tp, ok := p.(*hir.TuplePat); return tp.Args, ok })
	case types.Tuple:
		return try("", t.Elems, func(p hir.Pat) ([]hir.Pat, bool) { tp, ok := p.(*hir.TuplePat); return tp.Args, ok })
	}
	is := func(v any) func(p hir.Pat) ([]hir.Pat, bool) {
		return func(p hir.Pat) ([]hir.Pat, bool) { k, ok := p.(*hir.ConstPat); return nil, ok && k.Value.V == v }
	}
	if t.Kind == types.Bool {
		for _, v := range []bool{true, false} {
			if w := try(map[bool]string{true: "true", false: "false"}[v], nil, is(v)); w != nil {
				return w
			}
		}
		return nil
	}
	seen := map[any]bool{}
	for _, r := range flat {
		if k, ok := r[0].(*hir.ConstPat); ok && !seen[k.Value.V] {
			seen[k.Value.V] = true
			if w := try("this value", nil, is(k.Value.V)); w != nil {
				return w
			}
		}
	}
	return try("any other "+c.ts(t), nil, func(hir.Pat) ([]hir.Pat, bool) { return nil, false })
}

package check

import (
	"go/constant"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// fn is the state of checking one function body or one constant expression.
type fn struct {
	c *checker
	tscope
	info   *info
	hf     *hir.Func
	result *types.Type
	note   string // the instantiation, for messages

	parent  *fn // of a closure
	lit     *ast.FuncLit
	late    bool // a deferred func literal: it sees variables as they are when it runs
	lift    bool // the closure runs exactly once, as a task or deferred call
	task    bool // and it runs as a task
	caps    map[*variable]*variable
	capVals []hir.Expr
	mutates bool // changes a captured variable
	holds   bool // captured something by borrow

	out     *[]hir.Stmt
	scope   *scope
	jumps   []*jump
	deps    []*hir.Func
	inGo    bool // checking the callee and arguments of a go statement
	inScope int  // depth of scope { } blocks
	inLoop  int
	noLend  int          // inside the arguments of go or defer
	defers  *opd         // the hidden list, when there are defers in loops
	nclo    int          // closures so far, on the outermost function
	through []*hir.Local // see deferThrough, of the defer being checked
	takes   []hir.Stmt   // what a closure's body starts with: see captureGiven
	iota    *int
	named   *localFunc // f is the body of a local function
	defines []string   // the names on the left of the declaration being checked
	infers  bool       // the first return decides the result type
	konst   *konstExpr // set when this is no function but a constant expression
}

// info is what one pass over a function learns for the next one. The first pass
// assumes that nothing borrowed is changed; when that turns out wrong, the
// function is checked again.
type info struct {
	mutBind   map[*ast.BindPat]bool // pattern bindings that need a mutable borrow
	capMut    map[capKey]bool       // captures that need one
	localCaps map[*ast.FuncLit][]capKey
	wraps     map[capKey]*ast.FuncLit
	synth     map[any]*ast.FuncLit // the literal a go or defer is rewritten to
	loopDefer bool
	again     bool
}

type capKey struct {
	lit  *ast.FuncLit
	pos  ast.Pos
	name string
}

type scope struct {
	up    *scope
	vars  map[string]*variable
	order []*variable
	konst map[string]*opd
	types *localType // tscope.local outside this scope
}

type variable struct {
	name  string
	pos   ast.Pos
	local *hir.Local
	t     *types.Type
	fn    *fn
	lf    *localFunc // the name of a local function
	byRef bool       // the local holds a borrow of the variable the source names
	ro    string     // why it can't be changed; "" if it can
	up    func()     // asks for the mutable version of a binding or capture
	owned bool       // may be moved out of
	param int        // index of the parameter of the outermost function, or -1
	used  bool
	noUse bool // no complaint when unused
	// For func values: what is known about the closure.
	clo     cloKind
	borrows bool       // holds a closure that borrows
	window  bool       // holds xs[a:b]
	recast  bool       // a &mut Iface made from a value of another interface
	whole   string     // a pattern binding: the owned local it is a part of
	fields  *fieldsVar // a fields loop variable (check/fields.go)
	give    bool       // a deferred call's temporary that its closure takes
}

type cloKind int

const (
	cloUnknown cloKind = iota
	cloPure            // changes nothing it captured
	cloMut             // changes something
)

type jump struct {
	label  string
	hl     *hir.Label
	cont   *hir.Label // continue target, when it differs from hl (unrolled rounds)
	loop   bool
	broken bool
	plain  bool // a labelled block: only break with its label leaves it
}

// opd is the result of checking an expression: a value, a place or a constant.
type opd struct {
	x     hir.Expr
	t     *types.Type // nil for an untyped constant
	pos   ast.Pos
	name  string // source text, for messages
	place bool

	cv constant.Value // constants; x is nil
	ut utKind

	// Places only.
	ro  string    // why it can't be changed; "" if it can
	up  func()    // must be called when it is changed
	v   *variable // the place is exactly this variable
	box bool      // the place is *v

	// What a mutable use of a shared borrow stored here would need (see variable.up).
	bindUp func()

	tempOK  bool // a mutable borrow of an unnamed value is fine (receivers)
	window  bool // made by x[a:b]
	src     *opd // the x of x[a:b], when it's written right here
	clo     cloKind
	borrows bool   // a closure that captured by borrow
	fparam  int    // func parameter this value is, or -1
	recast  bool   // see variable.recast
	parts   []*opd // of a concatenation that is a single __str_concat call

	whole   string   // see variable.whole
	noValue *ast.Pos // for a match without a value: the arm that has none
}

type utKind int

const (
	utNone utKind = iota
	utBool
	utInt
	utRune
	utFloat
	utString
)

func (o *opd) isBad(c *checker) bool { return o.t == c.bad }

func (c *checker) badOpd(pos ast.Pos) *opd {
	return &opd{x: &hir.Repeat{T: hir.T{Ty: c.bad, Pos: pos}}, t: c.bad, pos: pos, fparam: -1}
}

func ht(t *types.Type, pos ast.Pos) hir.T { return hir.T{Ty: t, Pos: pos} }

func val(x hir.Expr, t *types.Type, pos ast.Pos) *opd { return &opd{x: x, t: t, pos: pos, fparam: -1} }

func konst(cv constant.Value, ut utKind, t *types.Type, pos ast.Pos) *opd {
	return &opd{cv: cv, ut: ut, t: t, pos: pos, fparam: -1}
}

func (f *fn) errf(pos ast.Pos, format string, args ...any) *diag.Diag {
	d := f.c.errf(pos, format, args...)
	f.c.fnDiags = append(f.c.fnDiags, len(f.c.d.Diags)-1)
	if f.note != "" {
		in := f.note
		if from := f.c.from; from != nil && from.field != "" {
			in += ", for field " + from.field
		}
		d.Msg += " (in " + in + ")"
	}
	return d
}

func (f *fn) bad(pos ast.Pos, format string, args ...any) *opd {
	f.errf(pos, format, args...)
	return f.c.badOpd(pos)
}

func (f *fn) emit(s hir.Stmt) { *f.out = append(*f.out, s) }

func (f *fn) emitCall(pos ast.Pos, o *opd) { f.emit(&hir.ExprStmt{X: o.x, Pos: pos}) }

func (f *fn) dep(h *hir.Func) *hir.Func {
	f.deps = append(f.deps, h)
	return h
}

// block collects the statements body emits, in a scope of their own.
func (f *fn) block(body func()) *hir.Block {
	b := &hir.Block{}
	old := f.out
	f.out = &b.Stmts
	f.push()
	body()
	f.pop()
	f.out = old
	return b
}

// blockExpr is a block with a value.
func (f *fn) blockExpr(pos ast.Pos, body func() *opd) *opd {
	var o *opd
	b := f.block(func() { o = body() })
	if len(b.Stmts) == 0 && o.x != nil {
		return o
	}
	if o.cv != nil {
		o = val(f.toValue(o), f.typeOf(o), pos)
	}
	x := o.x
	if o.t.Kind == types.Void && isVoid(x) {
		x = nil
	}
	r := *o
	r.x = &hir.BlockExpr{T: ht(o.t, pos), Block: b, Value: x}
	r.place = false
	return &r
}

func isVoid(x hir.Expr) bool {
	b, ok := x.(*hir.BlockExpr)
	return ok && len(b.Block.Stmts) == 0 && b.Value == nil && b.Ty.Kind == types.Void
}

func (f *fn) void(pos ast.Pos) *opd {
	return val(&hir.BlockExpr{T: ht(f.c.tVoid, pos), Block: &hir.Block{}}, f.c.tVoid, pos)
}

func (f *fn) never(pos ast.Pos, stmts ...hir.Stmt) hir.Expr {
	return &hir.BlockExpr{T: ht(f.c.tNever, pos), Block: &hir.Block{Stmts: stmts}}
}

// ---- scopes and variables ----

func (f *fn) push() { f.scope = &scope{up: f.scope, vars: map[string]*variable{}, types: f.local} }

func (f *fn) pop() {
	for _, v := range f.scope.order {
		if !v.used && !v.noUse && v.name != "_" && v.name != "" && v.name[0] != '$' && !f.pkgStd() && !f.c.dropsLoudly(v.t) {
			f.errf(v.pos, "declared and not used: %s", v.name)
		}
	}
	f.local = f.scope.types
	f.scope = f.scope.up
}

// dropsLoudly reports whether a drop method runs when a t dies. An unused
// variable of such a type is there for that.
func (c *checker) dropsLoudly(t *types.Type) bool {
	seen := map[*types.Type]bool{}
	var walk func(t *types.Type) bool
	walk = func(t *types.Type) bool {
		if t == c.bad {
			return true
		}
		if seen[t] {
			return false
		}
		seen[t] = true
		switch t.Kind {
		case types.List, types.Array, types.Box:
			return walk(t.Elem)
		case types.Tuple:
			for _, e := range t.Elems {
				if walk(e) {
					return true
				}
			}
		case types.Struct, types.Enum:
			if o := origin(t); t.Named.DropFn != "" && o != nil && (o.pkg != c.prelude || o.d.Name == "Task") {
				return true
			}
			for _, a := range t.Named.Args {
				if walk(a) {
					return true
				}
			}
			if o := origin(t); o == nil || o.pkg == c.prelude {
				return false
			}
			for _, fd := range t.Named.Fields {
				if walk(fd.Type) {
					return true
				}
			}
		}
		return false
	}
	return walk(t)
}

// declare makes a variable visible in the current scope.
func (f *fn) declare(name string, t *types.Type, pos ast.Pos) *variable {
	v := &variable{name: name, pos: pos, t: t, fn: f, local: &hir.Local{Name: name, Type: t, Pos: pos}, owned: true, param: -1}
	if name != "_" && name != "" {
		f.scope.vars[name] = v
		f.scope.order = append(f.scope.order, v)
		f.c.noteVar(v, pos, true)
	}
	return v
}

// hidden is a variable the source doesn't have. It's emitted with its value.
func (f *fn) hidden(name string, o *opd) *opd {
	v, _ := f.hiddenLet(name, o)
	return v
}

func (f *fn) hiddenLet(name string, o *opd) (*opd, *hir.Let) {
	x := f.bindValue(o)
	t := x.Type()
	l := &hir.Local{Name: name, Type: t, Pos: o.pos}
	let := &hir.Let{Local: l, Init: x, Pos: o.pos, Extend: t.HoldsBorrow()}
	f.emit(let)
	v := f.synthVar(l)
	v.clo, v.borrows, v.window, v.ro = o.clo, o.borrows, o.window, ""
	return v, let
}

// synthVar is the operand for a local without a source variable.
func (f *fn) synthVar(l *hir.Local) *opd {
	v := &variable{name: l.Name, pos: l.Pos, t: l.Type, fn: f, local: l, owned: true, param: -1, used: true}
	return f.varOpd(v, l.Pos)
}

func (f *fn) moveOf(o *opd) *opd {
	return val(&hir.Move{T: ht(o.t, o.pos), Place: o.x}, o.t, o.pos)
}

func (f *fn) varOpd(v *variable, pos ast.Pos) *opd {
	if v.lf != nil {
		return f.localValue(v, pos)
	}
	o := &opd{x: &hir.Var{T: ht(v.local.Type, pos), Local: v.local}, t: v.t, pos: pos, name: v.name, place: true,
		ro: v.ro, up: v.up, v: v, clo: v.clo, borrows: v.borrows, window: v.window, recast: v.recast, fparam: v.param, bindUp: v.up, whole: v.whole}
	if v.byRef {
		o.x = &hir.Deref{T: ht(v.t, pos), X: o.x}
	}
	if v.t.Kind == types.Void {
		o = f.void(pos)
	}
	return o
}

// lookupVar finds a local variable, capturing it if it belongs to an enclosing
// function.
func (f *fn) lookupVar(name string, pos ast.Pos) *variable {
	for s := f.scope; s != nil; s = s.up {
		if v, ok := s.vars[name]; ok {
			f.c.noteVar(v, pos, false)
			return v
		}
	}
	if f.parent == nil {
		return nil
	}
	v := f.parent.lookupVar(name, pos)
	if v == nil || v.lf != nil || v.t == f.c.bad || v.t.Kind == types.Void {
		return v
	}
	return f.capture(v, pos)
}

func (f *fn) lookupConst(name string) *opd {
	for g := f; g != nil; g = g.parent {
		for s := g.scope; s != nil; s = s.up {
			if o, ok := s.konst[name]; ok {
				return o
			}
			if _, ok := s.vars[name]; ok {
				return nil
			}
		}
	}
	return nil
}

// capture makes an outer variable available in a closure (SPEC 6).
func (f *fn) capture(outer *variable, pos ast.Pos) *variable {
	if v := f.caps[outer]; v != nil {
		return v
	}
	c, p := f.c, f.parent
	outer.used = true
	if outer.fields != nil {
		f.errf(pos, "%s is a compile-time loop variable and can't be used in a func", outer.name)
		v := &variable{name: outer.name, pos: outer.pos, t: c.bad, fn: f, param: outer.param, used: true, local: &hir.Local{Name: outer.name, Type: c.bad, Pos: pos}}
		f.caps[outer] = v
		return v
	}
	key := capKey{f.lit, outer.pos, outer.name}
	from := p.varOpd(outer, pos)
	v := &variable{name: outer.name, pos: outer.pos, t: outer.t, fn: f, param: outer.param, used: true, clo: outer.clo, recast: outer.recast}
	needMut := f.info.capMut[key]
	up := func() {
		if from.up != nil {
			from.up()
		}
		f.info.capMut[key] = true
		f.info.again = true
	}
	var x hir.Expr
	base := outer.t
	if base.Kind == types.Ref {
		base = base.Elem
	}
	if f.task && base.Kind == types.Func {
		f.shareFunc(from, pos)
	}
	switch {
	case f.lit.Own:
		if holdsRef(outer.t) && !f.lift || outer.byRef {
			f.errf(pos, "own func can't capture %s, which is borrowed", outer.name).Help = "clone it into a variable first: " + outer.name + "2 := " + outer.name + ".clone()"
			v.t = c.bad
			v.local = &hir.Local{Name: v.name, Type: c.bad, Pos: pos}
			return v
		}
		x = p.use(from, outer.t, "a capture")
		v.owned = f.lift
		if !f.lift {
			v.up = func() { f.mutates = true }
		}
	case outer.t.Kind == types.Ref && !outer.t.Mut:
		x = p.use(from, outer.t, "a capture")
		v.up = outer.up // a binding that could be mutable
		f.holds = true
		v.owned = true
	case outer.t.Kind == types.Ref:
		x = p.use(from, map[bool]*types.Type{true: outer.t, false: c.U.Ref(outer.t.Elem)}[needMut], "a capture")
		v.t = x.Type()
		if !needMut {
			v.up = up
		}
		f.holds = true
	case outer.give && !c.isCopy(outer.t) && !handsOnFuncs(outer.t):
		return f.captureGiven(outer, from, pos)
	case outer.give && !c.isCopy(outer.t):
		// The call can only borrow it: what is taken out of an environment
		// counts as borrowed where it holds a func value.
		x = p.moveOf(from).x
		v.up = func() { f.mutates = true }
	case needMut:
		x = p.borrow(from, true)
		v.byRef, f.holds = true, true
	case c.isCopy(outer.t) && !(f.late && p.topLevel(outer)):
		x = p.use(from, outer.t, "a capture")
		v.up, v.ro = up, outer.ro
	default:
		x = p.borrow(from, false)
		v.byRef, f.holds = true, true
		v.up, v.ro = up, outer.ro
	}
	if needMut || outer.clo == cloMut {
		f.mutates = true
	}
	v.local = &hir.Local{Name: v.name, Type: x.Type(), Pos: outer.pos}
	f.hf.Captures = append(f.hf.Captures, v.local)
	f.capVals = append(f.capVals, x)
	f.caps[outer] = v
	if f.named != nil {
		f.named.outer = append(f.named.outer, outer)
	}
	return v
}

// captureGiven captures a temporary made for a deferred call in a loop, which
// the closure that makes the call owns. That closure runs once at most, so its
// body takes the value out, and may give it away. The environment holds an
// Option: what drops it finds None after the call, and the value if the call
// never ran.
func (f *fn) captureGiven(outer *variable, from *opd, pos ast.Pos) *variable {
	c, p := f.c, f.parent
	ot := c.preludeType(pos, "Option", outer.t)
	held := &hir.Local{Name: outer.name, Type: ot, Pos: outer.pos}
	f.hf.Captures = append(f.hf.Captures, held)
	f.capVals = append(f.capVals, &hir.EnumLit{T: ht(ot, pos), Variant: 1, Args: []hir.Expr{p.moveOf(from).x}})
	f.mutates = true

	v := &variable{name: outer.name, pos: outer.pos, t: outer.t, fn: f, param: -1, used: true, owned: true, clo: outer.clo, recast: outer.recast,
		local: &hir.Local{Name: outer.name, Type: outer.t, Pos: outer.pos}}
	f.caps[outer] = v
	old := f.out
	f.out = &f.takes
	some := f.callMethod(f.synthVar(held), "take", nil, nil, pos)
	got := f.callMethod(some, "unwrap", nil, nil, pos)
	if !got.isBad(c) {
		f.emit(&hir.Let{Local: v.local, Init: got.x, Pos: pos})
	}
	f.out = old
	return v
}

// handsOnFuncs reports a value whose func values the borrow checker follows
// from one variable to the next: not those kept in a struct, a list or a box.
func handsOnFuncs(t *types.Type) bool {
	switch t.Kind {
	case types.Func:
		return true
	case types.Array:
		return handsOnFuncs(t.Elem)
	case types.Tuple:
		return slices.ContainsFunc(t.Elems, handsOnFuncs)
	case types.Enum:
		return slices.ContainsFunc(t.Named.Variants, func(v types.Variant) bool {
			return slices.ContainsFunc(v.Types, handsOnFuncs)
		})
	}
	return false
}

// holdsRef reports whether t has a borrow in it. Func values in lists and the
// like don't count: only a closure that owns its captures can be put there.
func holdsRef(t *types.Type) bool {
	switch t.Kind {
	case types.Ref:
		return true
	case types.Array, types.List, types.Box:
		return holdsRef(t.Elem)
	case types.Tuple:
		return slices.ContainsFunc(t.Elems, holdsRef)
	case types.Struct, types.Enum:
		return t.Named.View || slices.ContainsFunc(t.Named.Args, holdsRef)
	}
	return false
}

// topLevel reports whether a variable lives until the function returns.
func (f *fn) topLevel(v *variable) bool {
	for s := f.scope; s != nil; s = s.up {
		if s.vars[v.name] == v {
			return s.up == nil || s.up.up == nil
		}
	}
	return false
}

// shareFunc notes that a func value will be called from another task.
func (f *fn) shareFunc(o *opd, pos ast.Pos) {
	if o.fparam >= 0 {
		f.c.shared[paramRef{f.top().hf, o.fparam}] = true
	} else if o.clo == cloMut {
		f.errf(pos, "%s changes a variable it captured, so a task can't use it", o.text()).Help =
			"return the value from the task, or use an Atomic or a Mutex"
	}
}

func (f *fn) top() *fn {
	for f.parent != nil {
		f = f.parent
	}
	return f
}

// ---- operands ----

func (o *opd) text() string {
	if o.name == "" {
		return "this value"
	}
	return o.name
}

// describe names an operand and its type for a message.
func (f *fn) describe(o *opd) string {
	c := f.c
	if o.cv != nil && o.t == nil {
		s := map[utKind]string{utBool: "bool", utInt: "integer", utRune: "rune", utFloat: "float", utString: "string"}[o.ut]
		if o.name != "" {
			return o.name + " (a constant " + s + ")"
		}
		return "a constant " + s
	}
	t := o.t
	if t.Kind == types.Ref {
		if o.name != "" {
			return o.name + " (a borrowed " + c.ts(t.Elem) + ")"
		}
		return "a borrowed " + c.ts(t.Elem)
	}
	if o.name != "" {
		return o.name + " (type " + c.ts(t) + ")"
	}
	return "a value of type " + c.ts(t)
}

// typeOf is the type an operand has when nothing else is known.
func (f *fn) typeOf(o *opd) *types.Type {
	if o.t != nil {
		return o.t
	}
	c := f.c
	switch o.ut {
	case utBool:
		return c.tBool
	case utInt:
		return c.tInt
	case utRune:
		return c.tRune
	case utFloat:
		return c.tF64
	}
	return c.tString
}

// toValue turns an operand into a value of its own type, copying or moving.
func (f *fn) toValue(o *opd) hir.Expr {
	if o.cv != nil {
		return f.constExpr(o, f.typeOf(o))
	}
	return f.take(o, "")
}

// take reads a place by copying or moving it.
func (f *fn) take(o *opd, what string) hir.Expr {
	c := f.c
	if o.cv != nil {
		return f.constExpr(o, f.typeOf(o))
	}
	if !o.place || o.t == c.bad {
		return o.x
	}
	if c.isCopy(o.t) {
		return &hir.Copy{T: ht(o.t, o.pos), Place: o.x}
	}
	if o.t.Kind == types.Ref { // &mut: lend it on
		return f.borrow(f.deref(o), true)
	}
	if o.v != nil && o.v.owned && !o.v.byRef {
		return &hir.Move{T: ht(o.t, o.pos), Place: o.x}
	}
	f.cantMove(o, what)
	return f.c.badOpd(o.pos).x
}

func (f *fn) cantMove(o *opd, what string) {
	c := f.c
	if what != "" {
		what = " " + what
	}
	help := "write " + o.text() + ".clone() to get a copy of your own"
	if x, ok := o.x.(*hir.Field); ok {
		if v, ok := x.X.(*hir.Var); ok && v.Type().Kind == types.Struct && v.Type().Named.DropFn == "" {
			help += ", or move(" + o.text() + ") to take it and give up the rest of " + rootName(o.name)
		}
	}
	if o.whole != "" {
		help += ", or match on move(" + o.whole + ") to take its parts"
	}
	if o.name == "" {
		help = "write .clone() to get a copy of your own"
	}
	switch {
	case o.v != nil && o.v.fn != nil && o.v.fn.parent != nil && o.v.fn.caps != nil && f.isCapture(o.v):
		f.errf(o.pos, "%s was captured by this closure, which only borrows it, but%s needs to own it", o.text(), orDefault(what, " this")).Help = help
	case o.t.Kind == types.Func:
		f.errf(o.pos, "%s is only borrowed here, but%s needs to own it", o.text(), orDefault(what, " this")).Help = "call it there, or pass it to a parameter that borrows"
	default:
		h := f.errf(o.pos, "%s only borrows its %s here, but%s needs to own it", o.text(), c.ts(o.t), orDefault(what, " this"))
		h.Help = help
		if o.t.Kind == types.Enum {
			h.Help += ", or .take() to move it out and leave None behind"
			if !c.isPrelude(o.t, "Option") {
				h.Help = help
			}
		}
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (f *fn) isCapture(v *variable) bool { return f.captured(v) != nil }

// captured is the variable of an enclosing function that v stands for, or nil.
func (f *fn) captured(v *variable) *variable {
	for g := f; g != nil; g = g.parent {
		for o, w := range g.caps {
			if w == v {
				return o
			}
		}
	}
	return nil
}

// canMutate checks that a place may be changed, reporting why not.
func (f *fn) canMutate(o *opd, verb string) bool {
	if o.t == f.c.bad {
		return true
	}
	if o.ro != "" {
		h := f.errf(o.pos, "can't %s %s: %s", verb, o.text(), o.ro)
		if o.v != nil && o.v.param >= 0 || strings.Contains(o.ro, "parameter") {
			h.Help = "declare the parameter with mut to change the caller's value, or copy it first: y := " + rootName(o.name)
			if t := o.t; o.v != nil && o.v.t != nil && !f.c.isCopy(o.v.t) || t != nil && !f.c.isCopy(t) {
				h.Help += ".clone()"
			}
			if v := o.v; v == nil {
				if p := f.lookupVar(rootName(o.name), o.pos); p != nil && p.t != nil {
					t := p.t
					for t.Kind == types.Ref {
						t = t.Elem
					}
					if t.Kind == types.Box {
						h.Help = "a parameter is a reference already: declare " + p.name + " mut " + f.c.ts(t.Elem) + " (no *) to change the caller's value"
					} else if !f.c.isCopy(t) {
						h.Help = "declare the parameter with mut to change the caller's value, or copy it first: y := " + p.name + ".clone()"
					}
				}
			}
		}
		return false
	}
	if o.recast {
		f.errf(o.pos, "can't %s %s: it is a view of another interface value, which only its own methods can change", verb, o.text())
		return false
	}
	if o.up != nil {
		o.up()
	}
	return true
}

func rootName(s string) string {
	if i := strings.IndexAny(s, ".["); i >= 0 {
		s = s[:i]
	}
	return s
}

// borrow lends an operand; a value gets temporary storage.
func (f *fn) borrow(o *opd, mut bool) hir.Expr {
	c := f.c
	if o.cv != nil {
		o = val(f.constExpr(o, f.typeOf(o)), f.typeOf(o), o.pos)
	}
	if o.t == c.bad {
		return o.x
	}
	t := c.U.Ref(o.t)
	if mut {
		t = c.U.RefMut(o.t)
	}
	if !o.place {
		return &hir.Borrow{T: ht(t, o.pos), Place: &hir.Temp{T: ht(o.t, o.pos), X: o.x}, Mut: mut}
	}
	if mut && !f.canMutate(o, "change") {
		return c.badOpd(o.pos).x
	}
	if d, ok := o.x.(*hir.Deref); ok && d.X.Type() == t && !mut {
		if isPlace(d.X) {
			return &hir.Copy{T: ht(t, o.pos), Place: d.X}
		}
		return d.X
	}
	return &hir.Borrow{T: ht(t, o.pos), Place: o.x, Mut: mut}
}

func isPlace(x hir.Expr) bool {
	switch x.(type) {
	case *hir.Var, *hir.Field, *hir.Index, *hir.Deref, *hir.Temp:
		return true
	}
	return false
}

// asPlace gives a value temporary storage.
func (f *fn) asPlace(o *opd) *opd {
	if o.cv != nil {
		o = val(f.constExpr(o, f.typeOf(o)), f.typeOf(o), o.pos)
	}
	if o.place || o.t == f.c.bad {
		return o
	}
	r := *o
	r.x, r.place, r.v = &hir.Temp{T: ht(o.t, o.pos), X: o.x}, true, nil
	return &r
}

// deref follows a Ref, Box or Shared.
func (f *fn) deref(o *opd) *opd {
	c := f.c
	switch {
	case o.t.Kind == types.Ref:
		r := &opd{x: &hir.Deref{T: ht(o.t.Elem, o.pos), X: o.x}, t: o.t.Elem, pos: o.pos, name: o.name, place: true, fparam: o.fparam, clo: o.clo, window: o.window, recast: o.recast, whole: o.whole}
		switch {
		case o.t.Mut && o.place && o.v == nil:
			r.ro, r.up = o.ro, o.up
		case o.t.Mut:
			if o.v != nil {
				r.up = o.v.up
			}
		case o.bindUp != nil:
			r.up = o.bindUp
		case o.window:
			r.ro = "it's a borrowed window of a list"
		case o.v != nil && o.v.param >= 0:
			r.ro = "the parameter only borrows it"
		case o.v != nil:
			r.ro = o.v.name + " is a read-only borrow"
		default:
			r.ro = "it's a read-only borrow"
		}
		return r
	case o.t.Kind == types.Box:
		p := f.asPlace(o)
		return &opd{x: &hir.Deref{T: ht(o.t.Elem, o.pos), X: p.x}, t: o.t.Elem, pos: o.pos, name: o.name, place: true, ro: p.ro, up: p.up, fparam: -1}
	case c.isPrelude(o.t, "Shared"):
		for _, name := range []string{"__get", "get"} {
			if h := c.method(o.t, name); h.obj != nil {
				in := c.instantiate(h.obj, h.env, o.pos)
				call := &hir.Call{T: ht(in.result, o.pos), Fn: f.dep(in.hf), Args: []hir.Expr{f.borrow(o, false)}}
				r := f.deref(val(call, in.result, o.pos))
				r.name = o.name
				r.ro = "values behind shared are read-only"
				return r
			}
		}
	}
	return nil
}

func (f *fn) canDeref(t *types.Type) bool {
	return t.Kind == types.Ref || t.Kind == types.Box || f.c.isPrelude(t, "Shared")
}

// noRef strips borrows.
func (f *fn) noRef(o *opd) *opd {
	for o.t != nil && o.t.Kind == types.Ref {
		o = f.deref(o)
	}
	return o
}

// field is part i of a struct or tuple operand.
func (f *fn) field(o *opd, i int) *opd {
	var t *types.Type
	name := ""
	if o.t.Kind == types.Tuple {
		t, name = o.t.Elems[i], itoa(i)
	} else {
		t, name = o.t.Named.Fields[i].Type, o.t.Named.Fields[i].Name
	}
	p := f.asPlace(o)
	r := &opd{x: &hir.Field{T: ht(t, o.pos), X: p.x, Index: i}, t: t, pos: o.pos, place: true, ro: p.ro, up: p.up, fparam: -1}
	if o.name != "" {
		r.name = o.name + "." + name
	}
	return r
}

// bindValue is the value `x := o` gives x: constants get their default type,
// whole variables move, parts of something else are borrowed.
func (f *fn) bindValue(o *opd) hir.Expr {
	c := f.c
	switch {
	case o.cv != nil:
		return f.constExpr(o, f.typeOf(o))
	case !o.place || o.t == c.bad:
		return o.x
	case c.isCopy(o.t):
		if o.t.Kind == types.Ref && c.isCopy(o.t.Elem) && o.t.Elem.Kind != types.Ref {
			return f.take(f.deref(o), "")
		}
		return &hir.Copy{T: ht(o.t, o.pos), Place: o.x}
	case o.t.Kind == types.Ref && c.isCopy(o.t.Elem):
		return f.take(f.deref(o), "")
	case o.t.Kind == types.Ref:
		return f.borrow(f.deref(o), true)
	case o.v != nil && o.v.owned && !o.v.byRef:
		return &hir.Move{T: ht(o.t, o.pos), Place: o.x}
	}
	return f.borrow(o, false)
}

func (f *fn) same(a, b *types.Type) bool {
	if a == b {
		return true
	}
	// []int and `type Stack []int` mix, as in Go.
	c := f.c
	if c.base(a) != c.base(b) || a.Named != nil && b.Named != nil {
		return false
	}
	k := a.Kind
	return k == types.List || k == types.Array || k == types.Func
}

// use turns an operand into a value of type want. what says where it goes, for
// messages: "argument 1 of f".
func (f *fn) use(o *opd, want *types.Type, what string) hir.Expr {
	c := f.c
	if want == nil {
		return f.toValue(o)
	}
	if o.t == c.bad || want == c.bad {
		return c.badOpd(o.pos).x
	}
	if o.t != nil && o.t.Kind == types.Never {
		return o.x
	}
	if x := f.toError(o, want, what); x != nil {
		return x
	}
	if c.isIface(want) && (o.cv != nil || !f.same(o.t, want)) {
		if x := f.toIface(o, want, what); x != nil {
			return x
		}
	}
	if want.Kind == types.Ref && !want.Mut && !o.place { // a temporary for f(e error)
		if x := f.toError(o, want.Elem, what); x != nil {
			return f.borrow(val(x, x.Type(), o.pos), false)
		}
	}
	if want.Kind == types.Ref && want.Mut && c.isPrelude(want.Elem, "error") && o.t != nil && !c.isPrelude(f.noRef0(o.t), "error") && c.anyMethod(f.noRef0(o.t), "Error").obj != nil {
		f.errf(o.pos, "%s may replace the value, so it needs a variable of type error, not %s", what, c.ts(o.t))
		return c.badOpd(o.pos).x
	}
	if want.Kind == types.Ref && c.isIface(want.Elem) {
		if x, ok := f.lendIface(o, want, what); ok {
			return x
		}
	}
	if o.cv != nil {
		if want.Kind == types.Ref && want.Elem.Kind != types.String || want.Kind == types.Ref && want.Mut {
			if want.Mut && !o.tempOK {
				f.errf(o.pos, "%s needs a variable it can change, not a constant", what)
				return c.badOpd(o.pos).x
			}
			x := f.constExpr(o, want.Elem)
			return f.borrow(val(x, x.Type(), o.pos), want.Mut)
		}
		return f.constExpr(o, want)
	}
	if want.Kind == types.Ref {
		return f.useRef(o, want, what)
	}
	switch {
	case f.same(o.t, want):
		if cl, ok := o.x.(*hir.Closure); ok && want.Kind == types.Func && o.borrows && copiesOnly(cl) {
			cl.Heap = true // borrows nothing after all
		} else if want.Kind == types.Func && o.borrows {
			f.errf(o.pos, "this closure borrows the variables it uses, so %s can't keep it", what).Help = "write own func(..) to move them into the closure"
			return c.badOpd(o.pos).x
		}
		return f.take(o, orDefault(what, ""))
	case o.t.Kind == types.Ref && f.same(o.t.Elem, want):
		if c.isCopy(want) {
			return f.take(f.deref(o), what)
		}
		d := f.deref(o)
		f.cantMove(d, what)
		return c.badOpd(o.pos).x
	}
	f.mismatch(o, want, what)
	return c.badOpd(o.pos).x
}

// toError turns a value of a type with the method Error() string into an error.
// It returns nil if o isn't one.
func (f *fn) toError(o *opd, want *types.Type, what string) hir.Expr {
	c := f.c
	if !c.isPrelude(want, "error") || o.t == nil || o.t.Kind == types.Ref || c.isPrelude(o.t, "error") {
		return nil
	}
	if c.anyMethod(o.t, "Error").obj == nil {
		return nil // reported as a mismatch
	}
	if o.t.Kind == types.Box {
		f.errf(o.pos, "a %s can't be used as an error, which has a box of its own", c.ts(o.t)).Help = "give it the value itself, without the &"
		return c.badOpd(o.pos).x
	}
	x := f.toIface(o, c.failure(want), what)
	if x == nil {
		x = f.use(o, o.t, what)
	}
	if x.Type() == c.bad {
		return x
	}
	return f.toValue(f.preludeCall(o.pos, "__error_of", val(x, x.Type(), o.pos)))
}

func copiesOnly(cl *hir.Closure) bool {
	for _, x := range cl.Captured {
		if _, ok := x.(*hir.Copy); !ok || x.Type().HoldsBorrow() {
			return false
		}
	}
	return true
}

func (f *fn) useRef(o *opd, want *types.Type, what string) hir.Expr {
	c := f.c
	orig := o
	for {
		if c.isPrelude(o.t, "__Window") && want.Elem.Kind == types.List {
			if f.inGo && o.v != nil && o.v.owned && !o.v.byRef { // the task takes the window along
				o = f.moveOf(o)
			}
			o = f.windowList(o)
			o.tempOK = true
		}
		if o.t.Kind == types.Ref && f.same(o.t.Elem, want.Elem) {
			if !want.Mut && !o.t.Mut || want.Mut && o.t.Mut && !o.place {
				return f.take(o, what)
			}
			if want.Mut && o.window {
				if x := f.mutWindow(o); x != nil {
					return x
				}
			}
			return f.borrow(f.deref(o), want.Mut)
		}
		if f.same(o.t, want.Elem) {
			if want.Mut && !o.place && !o.tempOK {
				f.errf(o.pos, "%s is changed by the call, so it must be a variable", what).Help = "store the value in a variable first"
				return c.badOpd(o.pos).x
			}
			return f.borrow(o, want.Mut)
		}
		if !f.canDeref(o.t) {
			break
		}
		o = f.deref(o)
	}
	f.mismatch(orig, want, what)
	return c.badOpd(orig.pos).x
}

// mutWindow lends xs[a:b] to a parameter that changes elements: a list header
// with cap 0 over the same storage. Only for copy types, where nothing the
// callee does to the header can harm the owner.
func (f *fn) mutWindow(o *opd) hir.Expr {
	c := f.c
	lt := o.t.Elem
	if lt.Kind != types.List || !c.isCopy(lt.Elem) {
		return nil
	}
	if o.src == nil || !f.canMutate(o.src, "change") {
		return nil
	}
	if w, ok := o.x.(*hir.Window); ok {
		w.Mut = true // an exclusive loan on xs, which own follows through the header
	}
	b := f.blockExpr(o.pos, func() *opd {
		h := f.hidden("w", o)
		n := &hir.Intrinsic{T: ht(c.tInt, o.pos), Op: hir.Len, Args: []hir.Expr{f.borrow(f.deref(h), false)}}
		p := &hir.Intrinsic{T: ht(c.U.RawPtr(lt.Elem), o.pos), Op: hir.ListPtr, Args: []hir.Expr{f.borrow(f.deref(h), false)}}
		return val(&hir.Intrinsic{T: ht(lt, o.pos), Op: hir.ListFromRaw, Args: []hir.Expr{p, n, f.intConst(0, o.pos)}}, lt, o.pos)
	})
	b.tempOK = true
	return f.borrow(b, true)
}

// windowList is the list inside a window made by split_at_mut or chunks_mut.
func (f *fn) windowList(o *opd) *opd {
	r := f.field(o, 0)
	r.name, r.window, r.v = o.name, true, nil
	return r
}

func (f *fn) mismatch(o *opd, want *types.Type, what string) {
	c := f.c
	if o.t.Kind == types.Void {
		if o.noValue != nil {
			f.errf(*o.noValue, armNoValue)
			return
		}
		f.errf(o.pos, "%s has no value to use as %s", o.text(), what)
		return
	}
	w := want
	if w.Kind == types.Ref {
		w = w.Elem
	}
	h := f.errf(o.pos, "cannot use %s as %s in %s", f.describe(o), c.ts(w), orDefault(what, "this place"))
	t := o.t
	if t.Kind == types.Ref {
		t = t.Elem
	}
	switch {
	case c.isPrelude(w, "Result") && c.isPrelude(t, "error"):
		h.Help = "wrap it: Err(..)"
	case c.mismatchHelp(t, w) != "":
		h.Help = c.mismatchHelp(t, w)
	case t.IsNumber() && w.IsNumber():
		h.Help = "convert it: " + c.ts(w) + "(" + orDefault(o.name, "x") + ")"
	case c.isPrelude(w, "Result") && w.Named.Args[0] == t:
		h.Help = "wrap it: Ok(..)"
	case c.isPrelude(w, "Option") && w.Named.Args[0] == t:
		h.Help = "wrap it: Some(..)"
	case (c.isPrelude(t, "Option") || c.isPrelude(t, "Result")) && t.Named.Args[0] == w:
		h.Help = "take the value out with ?, match, .or(default) or .unwrap()"
	case t.Kind == types.Array && w.Kind == types.List && t.Elem == w.Elem:
		h.Help = "borrow it as a list: " + orDefault(o.name, "x") + "[:]"
	case w.Kind == types.Box && w.Elem == t:
		h.Help = "put it in a box: box(..)"
		if o.t.Kind == types.Ref {
			h.Help = "parameters already borrow: write x T to read or x mut T to change, and pass the value without &; to return a borrow write the result type &T"
		}
	case t.Kind == types.String && c.isPrelude(w, "error"):
		h.Help = "make an error: errorf(\"..\")"
	case c.isPrelude(w, "error") && c.anyMethod(t, "Error").obj != nil && what != "":
		name := orDefault(o.name, "x")
		if d, ok := o.x.(*hir.Deref); f.noRef0(o.t).Kind == types.Box || ok && d.X.Type().Kind == types.Box {
			name = "(*" + name + ")"
		}
		h.Help = "an error owns its value; make a copy: " + name + ".clone()"
	case c.isPrelude(w, "error") && t.Named != nil:
		h.Help = "a type with a method Error() string can be an error"
	case t.Kind == types.List && w.Kind == types.String && t.Elem == c.tByte:
		h.Help = "convert it: string(..)"
	}
}

func (f *fn) intConst(n int64, pos ast.Pos) hir.Expr {
	return &hir.Const{T: ht(f.c.tInt, pos), V: n}
}

func (f *fn) intOpd(n int64, pos ast.Pos) *opd {
	return konst(constant.MakeInt64(n), utNone, f.c.tInt, pos)
}

func (f *fn) strOpd(s string, pos ast.Pos) *opd {
	return konst(constant.MakeString(s), utString, nil, pos)
}

func itoa(i int) string { return constant.MakeInt64(int64(i)).ExactString() }

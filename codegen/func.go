package codegen

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// fn emits one function.
type fn struct {
	g                *gen
	f                *mir.Func
	head, body, cold strings.Builder
	ntmp, nlabel     int
	locals           []string // pointer to each local's storage
	term             bool     // the current LLVM block is closed

	dbg *funcDebug // nil without debug information
	cur string     // the current !DILocation
	// curIn is the copy of a function that cur lies in, if any.
	curIn *ast.Inlined

	// refSrc: locals set exactly once, by borrowing a place. A shared borrow of
	// a String or List drops the header's address and cap; this finds them again.
	refSrc  map[mir.LocalID]mir.Place
	taken   map[mir.LocalID]bool // borrowed somewhere: others may reach it
	mutable map[mir.LocalID]bool // borrowed mutably somewhere, or escaped
	written map[mir.LocalID]bool // assigned, whole or in part
	starts  map[any][]mir.LocalID
	marked  map[mir.LocalID]bool // has lifetime markers
	// temporaries without a StorageDead, which end in a Forget
	forgotten map[mir.LocalID]bool
	escaped   map[mir.LocalID]bool // address held as a raw pointer
	points    []blockKind          // where each pointer local points
	kind      map[string]blockKind // of LLVM pointers, where known

	sets     map[mir.LocalID]int // whole assignments of each local
	products map[mir.LocalID]product
}

func (e *fn) tmp() string {
	e.ntmp++
	return fmt.Sprintf("%%v%d", e.ntmp)
}

func (e *fn) label(kind string) string {
	e.nlabel++
	return fmt.Sprintf("%s%d", kind, e.nlabel)
}

func (e *fn) ins(format string, args ...any) {
	e.body.WriteString("  ")
	fmt.Fprintf(&e.body, format, args...)
	e.body.WriteByte('\n')
}

func (e *fn) val(format string, args ...any) string {
	v := e.tmp()
	e.ins("%s = "+format, append([]any{v}, args...)...)
	return v
}

func (e *fn) begin(label string) {
	e.body.WriteString(label + ":\n")
	e.term = false
}

// alloca adds a slot in the entry block.
func (e *fn) alloca(ty string, align int64) string {
	v := e.tmp()
	fmt.Fprintf(&e.head, "  %s = alloca %s, align %d\n", v, ty, align)
	return v
}

func (e *fn) slot(t *types.Type) string { return e.alloca(e.g.ty(t), e.allocaAlign(t)) }

// Large objects are 16-aligned: vectorised copies, and task scopes need it.
func (e *fn) allocaAlign(t *types.Type) int64 {
	if e.g.size(t) >= 16 {
		return 16
	}
	return e.g.alignOf(t)
}

// ---- ABI ----

type passKind int

const (
	passNone  passKind = iota // void
	passValue                 // one LLVM value
	passPair                  // shared &string / &[]T: ptr, len
	passPtr                   // pointer to memory of the caller (see frozen)
)

func (g *gen) pass(t *types.Type) passKind {
	switch {
	case isVoid(t):
		return passNone
	case isPair(t):
		return passPair
	case g.size(t) > 16:
		return passPtr
	}
	return passValue
}

func (g *gen) sret(res *types.Type) bool { return !isVoid(res) && g.size(res) > 16 }

// scalarExt is the C ABI's extension attribute.
func scalarExt(t *types.Type) string {
	switch t.Kind {
	case types.Bool, types.Uint8, types.Uint16:
		return " zeroext"
	case types.Int8, types.Int16:
		return " signext"
	}
	return ""
}

// paramInfo says what a borrowed parameter may promise.
type paramInfo struct{ nocapture bool }

// refAttrs are the attributes of the pointer of a Ref parameter.
func (g *gen) refAttrs(t *types.Type, pi paramInfo) string {
	pointee := t.Elem
	a := ""
	frozen := !g.interiorMut(pointee, map[*types.Type]bool{})
	if t.Mut || frozen {
		a += " noalias"
	}
	if !t.Mut && frozen {
		a += " readonly"
	}
	if pi.nocapture {
		a += " nocapture"
	}
	if !isPair(t) {
		a += " nonnull noundef"
		if s := g.size(pointee); s > 0 {
			a += fmt.Sprintf(" dereferenceable(%d) align %d", s, g.alignOf(pointee))
		}
	} else {
		a += " noundef"
	}
	return a
}

// canCapture reports whether f might keep a borrowed pointer after returning.
func canCapture(f *mir.Func) bool {
	res := f.Locals[0].Type
	if res.HoldsBorrow() || res.Kind == types.RawPtr {
		return true
	}
	for _, p := range f.Locals[1 : 1+f.NParams] {
		t := p.Type
		if t.Kind == types.RawPtr || t.Kind == types.Ref && t.Mut && t.Elem.HoldsBorrow() {
			return true
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			// Anything that can turn a borrow into a raw pointer or a func value.
			if a, ok := s.(*mir.Assign); ok {
				switch r := a.X.(type) {
				case *mir.Intrinsic:
					if escapingOp(r.Op) {
						return true
					}
				case *mir.FuncVal:
					return true
				}
			}
		}
	}
	return false
}

// ---- function ----

func (g *gen) function(f *mir.Func) {
	e := &fn{g: g, f: f, locals: make([]string, len(f.Locals)), kind: map[string]blockKind{}}
	e.kinds()
	e.scan()
	e.dbg = g.subprogram(f)
	if e.dbg != nil {
		e.cur = g.location(e.dbg, e.dbg.line, e.dbg.col, nil)
	}
	res := f.Locals[0].Type
	var params []string
	var entry strings.Builder // parameter spills
	sret := g.sret(res)
	if sret {
		params = append(params, fmt.Sprintf("ptr noalias nocapture noundef sret(%s) align %d %%ret", g.ty(res), g.alignOf(res)))
		e.locals[0] = "%ret"
	} else if !isVoid(res) {
		e.locals[0] = e.slot(res)
	}
	pi := paramInfo{nocapture: !canCapture(f)}
	for i := 1; i <= f.NParams; i++ {
		t := f.Locals[i].Type
		a := fmt.Sprintf("%%a%d", i)
		switch g.pass(t) {
		case passPair:
			params = append(params, "ptr"+g.refAttrs(t, pi)+" "+a+".p", "i64 noundef "+a+".n")
			s := e.slot(t)
			e.locals[i] = s
			fmt.Fprintf(&entry, "  store ptr %s.p, ptr %s, align 8\n", a, s)
			q := e.tmp()
			fmt.Fprintf(&entry, "  %s = getelementptr inbounds i8, ptr %s, i64 8\n  store i64 %s.n, ptr %s, align 8\n", q, s, a, q)
			c := e.tmp()
			fmt.Fprintf(&entry, "  %s = icmp sge i64 %s.n, 0\n  call void %s(i1 %s)\n", c, a, g.intrinsic("llvm.assume", "void", "i1 noundef"), c)
		case passPtr:
			attrs := ""
			e.locals[i] = a
			if t.IsCopy() {
				if e.written[mir.LocalID(i)] || e.mutable[mir.LocalID(i)] {
					e.locals[i] = e.slot(t)
					f := g.intrinsic("llvm.memcpy.p0.p0.i64", "void", "ptr noalias nocapture writeonly, ptr noalias nocapture readonly, i64, i1 immarg")
					fmt.Fprintf(&entry, "  call void %s(ptr align %d %s, ptr align %d %s, i64 %d, i1 false)\n", f, g.alignOf(t), e.locals[i], g.alignOf(t), a, g.size(t))
				}
				attrs = " readonly"
			}
			params = append(params, fmt.Sprintf("ptr noalias nocapture%s noundef nonnull align %d dereferenceable(%d) %s", attrs, g.alignOf(t), g.size(t), a))
		case passValue:
			attrs := ""
			switch {
			case t.Kind == types.Ref:
				attrs = g.refAttrs(t, pi)
			case t.Kind == types.Box:
				s := g.size(t.Elem)
				attrs = " noalias nonnull noundef"
				if s > 0 {
					attrs += fmt.Sprintf(" dereferenceable(%d)", s)
				}
			case g.isScalar(t):
				attrs = " noundef" + scalarExt(t)
			}
			params = append(params, g.regTy(t)+attrs+" "+a)
			s := e.slot(t)
			e.locals[i] = s
			v := a
			if t.Kind == types.Bool {
				v = e.tmp()
				fmt.Fprintf(&entry, "  %s = zext i1 %s to i8\n", v, a)
			}
			fmt.Fprintf(&entry, "  store %s %s, ptr %s, align %d\n", g.ty(t), v, s, g.alignOf(t))
		}
	}
	for i := f.NParams + 1; i < len(f.Locals); i++ {
		if t := f.Locals[i].Type; !isVoid(t) {
			e.locals[i] = e.slot(t)
		}
	}
	e.declareLocals(&entry)
	e.body.WriteString(entry.String())
	e.ins("br label %%bb%d", f.Blocks[0].ID)
	latches := e.latches()
	for _, b := range f.Blocks {
		e.begin(fmt.Sprintf("bb%d", b.ID))
		clear(e.products)
		for _, s := range b.Stmts {
			e.source(stmtPos(s))
			e.lifetimeStart(s)
			e.stmt(s)
			if e.term {
				break
			}
		}
		if !e.term {
			e.lifetimeStart(b.Term)
			e.terminator(b, latches)
		}
	}

	ret := "void"
	if !sret && !isVoid(res) {
		ret = g.regTy(res)
		if res.Kind == types.Box {
			ret = "nonnull " + ret
		}
	}
	attrs := "#0"
	switch {
	case g.o.Sanitize != "":
		attrs += " noinline" // an address into a frame that is gone must show
	case f.Inline:
		attrs += " alwaysinline"
	}
	if f.Cold {
		attrs += " cold"
	}
	if res.Kind == types.Never {
		attrs += " noreturn"
	}
	name, linkage := sym(f.Sym), "internal fastcc "
	if f.Sym == "alloy_main" { // the runtime calls it
		name, linkage = "@alloy_main", ""
	}
	text := e.head.String() + e.body.String() + e.cold.String()
	if e.dbg != nil {
		// The cold blocks mark their own places.
		start := g.location(e.dbg, e.dbg.line, e.dbg.col, nil)
		text = withLocations(text, start)
		attrs += " !dbg " + e.dbg.sp
	}
	fmt.Fprintf(&g.out, "\ndefine %s%s %s(%s) %s {\nentry:\n%s}\n",
		linkage, ret, name, strings.Join(params, ", "), attrs, text)
}

// latches finds loop back edges that may carry mustprogress: the loop has a
// way out.
func (e *fn) latches() map[*mir.Block]*mir.Block {
	preds := map[*mir.Block][]*mir.Block{}
	for _, b := range e.f.Blocks {
		for _, s := range mir.Succs(b.Term) {
			preds[s] = append(preds[s], b)
		}
	}
	res := map[*mir.Block]*mir.Block{}
	state := map[*mir.Block]int{}
	var walk func(b *mir.Block)
	walk = func(b *mir.Block) {
		state[b] = 1
		for _, s := range mir.Succs(b.Term) {
			switch state[s] {
			case 0:
				walk(s)
			case 1:
				if s.Loop && hasExit(s, b, preds) {
					res[b] = s
				}
			}
		}
		state[b] = 2
	}
	walk(e.f.Blocks[0])
	return res
}

func hasExit(head, latch *mir.Block, preds map[*mir.Block][]*mir.Block) bool {
	body := map[*mir.Block]bool{head: true}
	list := []*mir.Block{head}
	work := []*mir.Block{latch}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		if !body[b] {
			body[b] = true
			list = append(list, b)
			work = append(work, preds[b]...)
		}
	}
	for _, b := range list {
		if _, ok := b.Term.(*mir.Return); ok {
			return true
		}
		for _, s := range mir.Succs(b.Term) {
			if !body[s] {
				return true
			}
		}
	}
	return false
}

func (e *fn) loopMD(slow bool) string {
	g := e.g
	mp := g.cached("mustprogress", `!{!"llvm.loop.mustprogress"}`)
	if slow {
		// It runs when the test in front of its copy fails, so mostly on the way
		// to a panic. Keep it small.
		mp += ", " + g.cached("novector", `!{!"llvm.loop.vectorize.enable", i1 false}`) +
			", " + g.cached("nounroll", `!{!"llvm.loop.unroll.disable"}`)
	}
	n := fmt.Sprintf("!%d", len(g.meta))
	g.meta = append(g.meta, fmt.Sprintf("distinct !{%s, %s}", n, mp))
	return ", !llvm.loop " + n
}

func (e *fn) terminator(b *mir.Block, latches map[*mir.Block]*mir.Block) {
	loop := ""
	if latches[b] != nil {
		loop = e.loopMD(latches[b].Slow)
	}
	switch t := b.Term.(type) {
	case *mir.Goto:
		e.ins("br label %%bb%d%s", t.To.ID, loop)
	case *mir.If:
		c := e.operand(t.Cond)
		prof := ""
		switch t.Likely {
		case 1:
			prof = ", !prof " + e.g.branchWeights(2000, 1)
		case 2:
			prof = ", !prof " + e.g.branchWeights(1, 2000)
		}
		e.ins("br i1 %s, label %%bb%d, label %%bb%d%s%s", c, t.Then.ID, t.Else.ID, prof, loop)
	case *mir.Switch:
		x := e.operand(t.X)
		ty := e.g.regTy(t.X.Type)
		def := e.label("nodef")
		if t.Default != nil {
			def = fmt.Sprintf("bb%d", t.Default.ID)
		}
		var cases []string
		for i, v := range t.Vals {
			if ty == "i1" {
				v &= 1
			}
			cases = append(cases, fmt.Sprintf("%s %d, label %%bb%d", ty, v, t.To[i].ID))
		}
		e.ins("switch %s %s, label %%%s [ %s ]%s", ty, x, def, strings.Join(cases, " "), loop)
		if t.Default == nil {
			fmt.Fprintf(&e.cold, "%s:\n  unreachable\n", def)
		}
	case *mir.Return:
		res := e.f.Locals[0].Type
		if isVoid(res) || e.g.sret(res) {
			e.ins("ret void")
			return
		}
		v := e.load(e.locals[0], res)
		e.ins("ret %s %s", e.g.regTy(res), v)
	case *mir.Panic:
		e.source(t.Pos)
		e.panicString(t.Msg, t.Pos)
	case *mir.Unreachable, nil:
		e.ins("unreachable")
	}
}

// ---- panics ----

// where is the file and line arguments of a panic call.
func (e *fn) where(p ast.Pos) string {
	return fmt.Sprintf("ptr %s, i64 %d, i32 %d", e.g.str(p.File), len(p.File), p.Line)
}

// allocCall names an allocation call at pos. With CountAllocs on it is the
// _loc variant and extra holds its site arguments; with it off both are the
// plain call, byte-identical to before.
func (e *fn) allocCall(name string, pos ast.Pos) (call, extra string) {
	if !e.g.o.CountAllocs {
		return e.g.rt(name), ""
	}
	return e.g.rt(name + "_loc"), fmt.Sprintf(", ptr %s, i64 %d, i32 %d, i32 %d", e.g.str(pos.File), len(pos.File), pos.Line, pos.Col)
}

func (e *fn) panicString(msg mir.Operand, pos ast.Pos) {
	var ptr, n string
	switch {
	case isPair(msg.Type):
		v := e.operand(msg)
		ptr, n = e.val("extractvalue %s %s, 0", pairTy, v), e.val("extractvalue %s %s, 1", pairTy, v)
	default: // String or &mut String
		var a string
		if msg.Type.Kind == types.Ref {
			a = e.operand(msg)
		} else {
			a = e.operandAddr(msg)
		}
		ptr = e.val("load ptr, ptr %s, align 8%s", a, e.g.mark(outside))
		n = e.loadLen(a)
	}
	e.ins("call void %s(ptr %s, i64 %s, %s)%s", e.g.rt("rt_panic"), ptr, n, e.where(pos), e.noMerge())
	e.ins("unreachable")
	e.term = true
}

// noMerge keeps LLVM from folding two panics into one, which would lose the
// line in the stack trace.
func (e *fn) noMerge() string {
	if e.dbg == nil {
		return ""
	}
	return " nomerge"
}

// check branches to a cold block running call when bad is true.
func (e *fn) check(bad, call string) {
	p, ok := e.label("panic"), e.label("ok")
	e.ins("br i1 %s, label %%%s, label %%%s, !prof %s", bad, p, ok, e.g.branchWeights(1, 1<<20))
	if e.dbg != nil {
		e.cold.WriteString(locMark + e.cur + "\n")
	}
	fmt.Fprintf(&e.cold, "%s:\n  %s%s\n  unreachable\n", p, call, e.noMerge())
	e.begin(ok)
}

// ---- statements ----

func (e *fn) stmt(s mir.Stmt) {
	switch s := s.(type) {
	case *mir.Assign:
		e.assign(s)
	case *mir.Call:
		e.call(s)
	case *mir.Drop:
		e.drop(s.Place)
	case *mir.StorageDead:
		if e.marked[s.Local] {
			e.lifetime("end", s.Local)
		}
	case *mir.BoundsCheck:
		idx, ln := e.asI64(s.Idx), e.asI64(s.Len)
		pred, f := "uge", "rt_panic_index"
		if s.Slice {
			pred, f = "ugt", "rt_panic_slice"
		}
		bad := e.val("icmp %s i64 %s, %s", pred, idx, ln)
		e.check(bad, fmt.Sprintf("call void %s(i64 %s, i64 %s, %s)", e.g.rt(f), idx, ln, e.where(s.Pos)))
	case *mir.NonZero:
		x := e.operand(s.X)
		bad := e.val("icmp eq %s %s, 0", e.g.regTy(s.X.Type), x)
		e.check(bad, fmt.Sprintf("call void %s(%s)", e.g.rt("rt_panic_div"), e.where(s.Pos)))
	case *mir.Forget:
		if e.forgotten[s.Local] && e.marked[s.Local] {
			e.lifetime("end", s.Local)
		}
	case *mir.Hold, *mir.Keep:
	default:
		e.g.errorf("%s: unknown statement %T", e.f.Sym, s)
	}
}

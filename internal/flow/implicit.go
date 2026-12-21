package flow

import (
	"go/constant"
	"go/token"
	gotypes "go/types"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/allocid"
)

// Implicit allocation classes: operations that can allocate although the
// source spells no make, new or composite literal. They are an inventory
// for attribution only. They are deliberately not AllocSites: no analysis,
// plan or rewrite consumes them, so they can never become eligible, and
// AllocSite identities and ordinals are unaffected by them.
const (
	ImplicitClosure          = allocid.KindClosure
	ImplicitBoxing           = allocid.KindBoxing
	ImplicitAppendGrowth     = allocid.KindAppendGrowth
	ImplicitStringConcat     = allocid.KindStringConcat
	ImplicitStringConversion = allocid.KindStringConversion
	ImplicitMapGrowth        = allocid.KindMapGrowth
	ImplicitGoroutineClosure = allocid.KindGoroutineClosure
	ImplicitDeferRecord      = allocid.KindDeferRecord
)

// ImplicitClasses lists the inventoried classes in report order.
var ImplicitClasses = []string{
	ImplicitClosure, ImplicitBoxing, ImplicitAppendGrowth, ImplicitStringConcat,
	ImplicitStringConversion, ImplicitMapGrowth, ImplicitGoroutineClosure, ImplicitDeferRecord,
}

// Reasons an operation of an inventoried class is excluded: it is known
// statically not to allocate on the heap, or its cost belongs to an
// allocation site on the same line.
const (
	ExcludePointerShaped  = "pointer_shaped_value"
	ExcludeConstant       = "constant_value"
	ExcludeZeroSize       = "zero_size_value"
	ExcludeSingleByte     = "single_byte_value"
	ExcludeNoElements     = "no_appended_elements"
	ExcludeZeroCopy       = "zero_copy_conversion"
	ExcludeWithMakeMap    = "counted_with_make_map"
	ExcludeNoWrapper      = "no_wrapper_closure"
	ExcludeDeferNotInLoop = "defer_not_in_loop"
)

// Position sources. SSA records no position for most interface
// conversions, so their line is taken from the instruction that uses the
// boxed value. Such a column does not name the operand.
const (
	PositionInstruction = "instruction"
	PositionLiteral     = "function_literal"
	PositionUse         = "use"
)

// ImplicitSite is one operation that may allocate.
type ImplicitSite struct {
	ID             string
	Key            allocid.ID
	Class          string
	Function       *ssa.Function
	Instr          ssa.Instruction
	Position       string
	PositionSource string
	InLoop         bool
}

// ImplicitExclusion is one operation of an inventoried class that is known
// not to allocate.
type ImplicitExclusion struct {
	Class    string
	Reason   string
	Function *ssa.Function
	Position string
}

// ImplicitSites lists the implicit allocation operations in scope, and the
// operations of those classes that were excluded, in function order.
func (g *Graph) ImplicitSites() ([]*ImplicitSite, []ImplicitExclusion) {
	var sites []*ImplicitSite
	var excluded []ImplicitExclusion
	for _, fn := range g.Functions {
		s, e := g.implicitIn(fn)
		sites = append(sites, s...)
		excluded = append(excluded, e...)
	}
	return sites, excluded
}

func (g *Graph) implicitIn(fn *ssa.Function) ([]*ImplicitSite, []ImplicitExclusion) {
	var sites []*ImplicitSite
	var excluded []ImplicitExclusion
	ordinal := map[string]int{}
	for _, b := range fn.Blocks {
		inLoop := blockInLoop(b)
		for _, instr := range b.Instrs {
			class, reason := classifyImplicit(instr, inLoop)
			if class == "" {
				continue
			}
			pos, source := g.implicitPosition(instr)
			if reason != "" && !pos.IsValid() {
				continue // compiler-built, such as range-over-func checks
			}
			if reason != "" {
				excluded = append(excluded, ImplicitExclusion{Class: class, Reason: reason, Function: fn, Position: positionString(pos)})
				continue
			}
			ordinal[class]++
			key := allocid.FromTokenPosition(pos, pkgOf(fn), fn.String(), class, ordinal[class])
			sites = append(sites, &ImplicitSite{
				ID: key.String(), Key: key, Class: class, Function: fn, Instr: instr,
				Position: positionString(pos), PositionSource: source, InLoop: inLoop,
			})
		}
	}
	return sites, excluded
}

func positionString(p token.Position) string {
	if !p.IsValid() {
		return ""
	}
	return p.String()
}

// classifyImplicit returns the class of instr, or "" when it belongs to
// none, and the exclusion reason when it is known not to allocate.
func classifyImplicit(instr ssa.Instruction, inLoop bool) (string, string) {
	switch v := instr.(type) {
	case *ssa.MakeClosure:
		return ImplicitClosure, ""
	case *ssa.MakeInterface:
		return ImplicitBoxing, boxingExclusion(v.X)
	case *ssa.Call:
		if b, ok := v.Call.Value.(*ssa.Builtin); ok && b.Name() == "append" {
			// SSA passes a nil slice when nothing is appended.
			if len(v.Call.Args) < 2 || emptyConstant(v.Call.Args[1]) {
				return ImplicitAppendGrowth, ExcludeNoElements
			}
			return ImplicitAppendGrowth, ""
		}
	case *ssa.BinOp:
		if isConcat(v) && !foldsIntoParent(v) {
			return ImplicitStringConcat, ""
		}
	case *ssa.Convert:
		if !allocatingConversion(v.X.Type(), v.Type()) {
			return "", ""
		}
		if isString(v.Type()) && onlyInspected(v) {
			return ImplicitStringConversion, ExcludeZeroCopy
		}
		return ImplicitStringConversion, ""
	case *ssa.MapUpdate:
		// A literal's inserts are that map's own storage, which the
		// make_map site already takes. No size hint rules out growth: a
		// small one allocates on first insert, and large keys or values
		// allocate per entry.
		if m, ok := v.Map.(*ssa.MakeMap); ok && m.Block() == v.Block() && sameLine(m, v) {
			return ImplicitMapGrowth, ExcludeWithMakeMap
		}
		return ImplicitMapGrowth, ""
	case *ssa.Go:
		// `go f(x)` wraps the call and its arguments in a closure, and so
		// does `go f()` through a func value. Constant arguments are not
		// told apart: SSA folds variables into constants that the
		// compiler still captures.
		if v.Call.StaticCallee() != nil && len(v.Call.Args) == 0 {
			return ImplicitGoroutineClosure, ExcludeNoWrapper
		}
		return ImplicitGoroutineClosure, ""
	case *ssa.Defer:
		// DeferStack is set in a range-over-func body, whose defers
		// register on the enclosing function and are never open-coded.
		if !inLoop && v.DeferStack == nil {
			return ImplicitDeferRecord, ExcludeDeferNotInLoop
		}
		return ImplicitDeferRecord, ""
	}
	return "", ""
}

// emptyConstant reports a nil slice or an empty string.
func emptyConstant(v ssa.Value) bool {
	c, ok := v.(*ssa.Const)
	if !ok {
		return false
	}
	return c.Value == nil || c.Value.Kind() == constant.String && constant.StringVal(c.Value) == ""
}

func sameLine(a, b ssa.Instruction) bool {
	fset := a.Parent().Prog.Fset
	return a.Pos().IsValid() && b.Pos().IsValid() && fset.Position(a.Pos()).Line == fset.Position(b.Pos()).Line
}

// boxingExclusion reports why converting x to an interface cannot
// allocate, or "".
func boxingExclusion(x ssa.Value) string {
	// A Const without a value is the zero value of an aggregate or type
	// parameter, which boxing does allocate.
	if c, ok := x.(*ssa.Const); ok && c.Value != nil {
		return ExcludeConstant
	}
	t := x.Type()
	switch {
	case pointerShaped(t):
		return ExcludePointerShaped
	case zeroSize(t):
		return ExcludeZeroSize
	}
	if b, ok := t.Underlying().(*gotypes.Basic); ok {
		switch b.Kind() {
		case gotypes.Bool, gotypes.Int8, gotypes.Uint8:
			return ExcludeSingleByte
		}
	}
	return ""
}

func pointerShaped(t gotypes.Type) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Pointer, *gotypes.Chan, *gotypes.Map, *gotypes.Signature:
		return true
	case *gotypes.Basic:
		return u.Kind() == gotypes.UnsafePointer
	case *gotypes.Struct:
		return u.NumFields() == 1 && pointerShaped(u.Field(0).Type())
	case *gotypes.Array:
		return u.Len() == 1 && pointerShaped(u.Elem())
	}
	return false
}

func zeroSize(t gotypes.Type) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if !zeroSize(u.Field(i).Type()) {
				return false
			}
		}
		return true
	case *gotypes.Array:
		return u.Len() == 0 || zeroSize(u.Elem())
	}
	return false
}

func isString(t gotypes.Type) bool {
	b, ok := t.Underlying().(*gotypes.Basic)
	return ok && b.Info()&gotypes.IsString != 0
}

func byteOrRuneSlice(t gotypes.Type) bool {
	s, ok := t.Underlying().(*gotypes.Slice)
	if !ok {
		return false
	}
	b, ok := s.Elem().Underlying().(*gotypes.Basic)
	return ok && (b.Kind() == gotypes.Uint8 || b.Kind() == gotypes.Int32)
}

// allocatingConversion covers string<->[]byte, string<->[]rune and
// integer->string. Other conversions copy no storage.
func allocatingConversion(from, to gotypes.Type) bool {
	if isString(to) {
		b, ok := from.Underlying().(*gotypes.Basic)
		return byteOrRuneSlice(from) || ok && b.Info()&gotypes.IsInteger != 0
	}
	return isString(from) && byteOrRuneSlice(to)
}

// onlyInspected reports a converted string that is compared or used as a
// map lookup key where it is written, which the compiler does without
// copying. A string kept in a variable is copied; SSA hides the variable,
// so only a single use on the conversion's line qualifies.
func onlyInspected(v *ssa.Convert) bool {
	if !byteOrRuneSlice(v.X.Type()) || v.Referrers() == nil || len(*v.Referrers()) != 1 || !sameLine(v, (*v.Referrers())[0]) {
		return false
	}
	for _, r := range *v.Referrers() {
		switch u := r.(type) {
		case *ssa.Lookup:
			if u.Index != ssa.Value(v) {
				return false
			}
		case *ssa.BinOp:
			if u.Op != token.EQL && u.Op != token.NEQ && u.Op != token.LSS &&
				u.Op != token.LEQ && u.Op != token.GTR && u.Op != token.GEQ {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func isConcat(v *ssa.BinOp) bool { return v.Op == token.ADD && isString(v.Type()) }

// foldsIntoParent reports an inner term of an a+b+c chain: the compiler
// allocates once for the whole chain, at the outermost operator.
func foldsIntoParent(v *ssa.BinOp) bool {
	refs := v.Referrers()
	if refs == nil || len(*refs) != 1 {
		return false
	}
	p, ok := (*refs)[0].(*ssa.BinOp)
	if !ok || !isConcat(p) || p.Block() != v.Block() {
		return false
	}
	fset := v.Parent().Prog.Fset
	return fset.Position(p.Pos()).Line == fset.Position(v.Pos()).Line
}

func (g *Graph) implicitPosition(instr ssa.Instruction) (token.Position, string) {
	if g.Prog == nil || g.Prog.SSA == nil || g.Prog.SSA.Fset == nil {
		return token.Position{}, PositionInstruction
	}
	fset := g.Prog.SSA.Fset
	if instr.Pos().IsValid() {
		return fset.Position(instr.Pos()), PositionInstruction
	}
	switch v := instr.(type) {
	case *ssa.MakeClosure:
		if f, ok := v.Fn.(*ssa.Function); ok && f.Pos().IsValid() {
			return fset.Position(f.Pos()), PositionLiteral
		}
	case *ssa.MakeInterface:
		return fset.Position(usePosition(v)), PositionUse
	}
	return token.Position{}, PositionInstruction
}

// usePosition is the position of the nearest instruction that consumes v.
// A store into a compiler-built array (variadic arguments, composite
// literals) has none itself; the array's own position stands in.
func usePosition(v ssa.Value) token.Pos {
	queue := []ssa.Value{v}
	seen := map[ssa.Value]bool{v: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.Referrers() == nil {
			continue
		}
		for _, r := range *cur.Referrers() {
			if r.Pos().IsValid() {
				return r.Pos()
			}
			if s, ok := r.(*ssa.Store); ok {
				if root := RootOfAddr(s.Addr); root.Pos().IsValid() {
					return root.Pos()
				}
			}
			if next, ok := r.(ssa.Value); ok && !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return token.NoPos
}

// AppendScratch reports the argument array SSA builds for the elements of
// `append(s, a, b)`. The compiler writes the elements straight into the
// slice, so no such array is ever allocated: it remains an AllocSite, but
// no profiled cost can be its own.
func AppendScratch(s *AllocSite) bool {
	a, ok := s.Instr.(*ssa.Alloc)
	if !ok || a.Comment != "varargs" || a.Referrers() == nil {
		return false
	}
	appended := false
	for _, r := range *a.Referrers() {
		slice, ok := r.(*ssa.Slice)
		if !ok {
			continue // the element stores
		}
		for _, u := range *slice.Referrers() {
			call, ok := u.(*ssa.Call)
			if !ok {
				return false
			}
			if b, ok := call.Call.Value.(*ssa.Builtin); !ok || b.Name() != "append" {
				return false
			}
			appended = true
		}
	}
	return appended
}

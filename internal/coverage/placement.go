package coverage

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// Placements of an analysed site: where its storage lives, and who says so.
// Only the first two rule out heap work, so only they leave the baseline.
const (
	// PlacementEliminated: no storage exists. The compiler writes the
	// elements of append(s, a, b) straight into the slice, so the argument
	// array SSA shows is never built.
	PlacementEliminated = "eliminated"
	// PlacementCompilerStack: the compiler's own diagnostics keep it off
	// the heap.
	PlacementCompilerStack = "compiler_stack"
	// PlacementCompilerHeap: the compiler says it is on the heap.
	PlacementCompilerHeap = "compiler_heap"
	// PlacementSSAGuess: SSA shows a local whose address does not leave the
	// function, or a captured variable that is never reassigned, and no
	// compiler verdict was found. The compiler still moves the first to the
	// heap when it is too large, and shares the second when it is.
	PlacementSSAGuess = "ssa_guess"
	// PlacementUnknown: SSA counts it as a heap allocation and the compiler
	// did not rule that out.
	PlacementUnknown = "unknown"
)

// compilerView answers where the compiler put one allocation. It matches a
// diagnostic by full path, position and the text the compiler prints for
// that kind of operation, so a message about a neighbour on the same line,
// or about a file of the same name elsewhere, settles nothing.
type compilerView struct {
	byLine map[string][]EscapeDiagnostic
	// complete holds the files whose package golife itself compiled with
	// -m. Only there does silence about a variable mean something: the
	// compiler names every variable it moves to the heap.
	complete map[string]bool
	// moved holds the name of every variable reported as moved to the heap,
	// wherever the message is. The compiler prints the position of the
	// outermost call when it inlined the code, a line without a column past
	// column 255, and the clause instead of the declaration in a type switch.
	// So the message for a variable need not be at the variable, and silence
	// is no verdict on a variable that shares its name with a moved one.
	//
	// A copy of a function inlined into a package compiled without -m prints
	// nothing here. It moves no more than the function itself does: a local
	// reaches the caller only through a parameter, a result or a global, and
	// the function's own compilation already assumes the worst of those. The
	// exception is a copy inside the function's own recursion, which is in the
	// same package and so is printed.
	moved map[string]bool
	// declared maps the position of each declared variable to its name.
	declared map[token.Pos]string
	// literal maps the brace of a literal that yields a pointer to the
	// position the compiler reports it at: the & operator, or the brace when
	// the & is elided inside another literal.
	literal map[token.Pos]token.Pos
}

// movedName returns the variable a "moved to heap" message names. The
// compiler qualifies it when the code comes from another package.
func movedName(msg string) (string, bool) {
	name, ok := strings.CutPrefix(msg, "moved to heap: ")
	return name[strings.LastIndex(name, ".")+1:], ok
}

func lineOf(file string, line int) string { return filepath.Clean(file) + ":" + strconv.Itoa(line) }

func newCompilerView(prog *load.Program, diags []EscapeDiagnostic, ran bool) *compilerView {
	v := &compilerView{byLine: map[string][]EscapeDiagnostic{}, complete: map[string]bool{}, moved: map[string]bool{},
		declared: map[token.Pos]string{}, literal: map[token.Pos]token.Pos{}}
	base := prog.Options.Dir
	if base == "" {
		base, _ = os.Getwd()
	}
	base, _ = filepath.Abs(base)
	own := map[string]bool{}
	if ran {
		for _, p := range prog.Packages {
			for _, f := range p.GoFiles {
				own[filepath.Clean(f)] = true
			}
		}
	}
	reported := map[string]bool{}
	for _, d := range diags {
		f := d.Path
		if f == "" {
			f = d.File
		}
		if !filepath.IsAbs(f) {
			f = filepath.Join(base, f)
		}
		f = filepath.Clean(f)
		reported[f] = true
		// A file without a single message may have been skipped by a build
		// that failed part way.
		if own[f] {
			v.complete[f] = true
		}
		if d.Kind == EscapeHeap || d.Kind == EscapeNoEscape {
			k := lineOf(f, d.Line)
			v.byLine[k] = append(v.byLine[k], d)
			if name, ok := movedName(d.Message); ok {
				v.moved[name] = true
			}
		}
	}
	packages.Visit(prog.Packages, nil, func(p *packages.Package) {
		if slices.ContainsFunc(p.GoFiles, func(f string) bool { return reported[filepath.Clean(f)] }) {
			v.readSyntax(p)
		}
	})
	return v
}

// readSyntax records the variables and pointer literals of p.
func (v *compilerView) readSyntax(p *packages.Package) {
	if p.TypesInfo == nil {
		return
	}
	for id, obj := range p.TypesInfo.Defs {
		if _, ok := obj.(*types.Var); ok {
			v.declared[id.Pos()] = id.Name
		}
	}
	for _, obj := range p.TypesInfo.Implicits { // type switch variables
		if x, ok := obj.(*types.Var); ok {
			v.declared[x.Pos()] = x.Name()
		}
	}
	for _, f := range p.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.UnaryExpr:
				if lit, ok := ast.Unparen(n.X).(*ast.CompositeLit); ok && n.Op == token.AND {
					v.literal[lit.Lbrace] = n.OpPos
				}
			case *ast.CompositeLit:
				if n.Type == nil && v.literal[n.Lbrace] == token.NoPos {
					v.literal[n.Lbrace] = n.Lbrace
				}
			}
			return true
		})
	}
}

// placementOf decides where the storage of a site lives.
func (v *compilerView) placementOf(site *flow.AllocSite, ssaHeap bool) string {
	if site != nil && flow.AppendScratch(site) {
		return PlacementEliminated
	}
	heap, off := v.verdict(site)
	switch {
	case heap:
		return PlacementCompilerHeap
	case off:
		return PlacementCompilerStack
	case !ssaHeap, copiedIntoClosures(site):
		return PlacementSSAGuess
	}
	return PlacementUnknown
}

func (v *compilerView) verdict(site *flow.AllocSite) (heap, off bool) {
	if v == nil || site == nil || site.Instr == nil || site.Instr.Parent() == nil {
		return false, false
	}
	fset := site.Instr.Parent().Prog.Fset
	// at collects the verdicts of the messages at pos that describe the site.
	at := func(pos token.Position, describes func(msg string) bool) {
		if pos.Column == 0 {
			return // a line alone does not say which operation is meant
		}
		for _, d := range v.byLine[lineOf(pos.Filename, pos.Line)] {
			if d.Col == pos.Column && describes(d.Message) {
				heap = heap || d.Kind == EscapeHeap
				off = off || d.Kind == EscapeNoEscape
			}
		}
	}
	prefix := func(p string) func(string) bool {
		return func(msg string) bool { return strings.HasPrefix(msg, p) }
	}
	a, ok := site.Instr.(*ssa.Alloc)
	if !ok {
		// A make whose size SSA could not fix, a map or a channel. "Does not
		// escape" is no verdict here: the storage is on the heap as soon as
		// it outgrows a small fixed buffer.
		at(fset.Position(site.Instr.Pos()), prefix("make("))
		return heap, false
	}
	pos := fset.Position(a.Pos())
	// The comment names the variable, or the kind of operation. A variable
	// may be called "new" or "varargs", so the declaration decides.
	switch name := v.declared[a.Pos()]; {
	case name != "" && name == a.Comment:
		at(pos, func(msg string) bool { moved, ok := movedName(msg); return ok && moved == name })
		off = !heap && !v.moved[name] && v.complete[filepath.Clean(pos.Filename)]
	case a.Comment == "varargs":
		for _, call := range callsTaking(a) {
			at(fset.Position(call.Pos()), prefix("... argument "))
		}
	case a.Comment == "makeslice":
		at(pos, prefix("make("))
	case a.Comment == "new":
		at(pos, prefix("new("))
	case a.Comment == "slicelit":
		at(pos, func(msg string) bool { return !strings.HasPrefix(msg, "&") && strings.Contains(msg, "{...}") })
	case a.Comment == "complit" && a.Heap:
		// A literal whose address is not taken is a temporary: no message
		// is about it, and its neighbour's is not either.
		if p, ok := v.literal[a.Pos()]; ok {
			at(fset.Position(p), prefix("&"))
		}
	}
	if generic(a.Parent()) {
		// Each instantiation is compiled where it is used, so the messages
		// seen need not cover this one.
		off = false
	}
	return heap, off && !heap
}

// callsTaking returns the calls that receive the variadic array a.
func callsTaking(a *ssa.Alloc) []*ssa.CallCommon {
	var out []*ssa.CallCommon
	for _, r := range *a.Referrers() {
		s, ok := r.(*ssa.Slice)
		if !ok {
			continue
		}
		for _, u := range *s.Referrers() {
			if c, ok := u.(ssa.CallInstruction); ok {
				out = append(out, c.Common())
			}
		}
	}
	return out
}

func generic(fn *ssa.Function) bool {
	for ; fn != nil; fn = fn.Parent() {
		if fn.Origin() != nil && fn.Origin() != fn || fn.TypeParams().Len() > 0 {
			return true
		}
	}
	return false
}

// copiedIntoClosures reports a captured variable that is written once and
// only read inside the closures. SSA gives every captured variable a heap
// cell; the compiler copies such a one into the closure instead when it is
// small, so the cell is not a second allocation beside the value it holds.
func copiedIntoClosures(site *flow.AllocSite) bool {
	if site == nil {
		return false
	}
	a, ok := site.Instr.(*ssa.Alloc)
	if !ok || !a.Heap || tooLargeToCopy(a) {
		return false
	}
	stores, captured := 0, false
	var onlyRead func(v ssa.Value, inClosure bool) bool
	onlyRead = func(v ssa.Value, inClosure bool) bool {
		for _, r := range *v.Referrers() {
			switch x := r.(type) {
			case *ssa.DebugRef:
			case *ssa.UnOp: // a load
			case *ssa.Store:
				if x.Addr != v || inClosure {
					return false
				}
				stores++
			case *ssa.MakeClosure:
				captured = true
				fn := x.Fn.(*ssa.Function)
				for i, b := range x.Bindings {
					if b == v && !onlyRead(fn.FreeVars[i], true) {
						return false
					}
				}
			default:
				return false
			}
		}
		return true
	}
	return onlyRead(a, false) && captured && stores == 1
}

// copiedLimit is the largest variable a closure holds a copy of. The compiler
// shares a larger one, which moves it to the heap with an escaping closure.
const copiedLimit = 128

func tooLargeToCopy(a *ssa.Alloc) bool {
	t := a.Type().Underlying().(*types.Pointer).Elem()
	return parametric(t) || gcSizes.Sizeof(t) > copiedLimit
}

// stackLimit is the compiler's largest variable on the stack.
const stackLimit = 128 << 10

// gcSizes are the 64-bit sizes. On a 32-bit target they are too large, which
// only leaves more bytes ambiguous.
var gcSizes = types.SizesFor("gc", "amd64")

// unseen finds lines with a heap variable that is no candidate for the bytes
// profiled there. SSA lists what one function's source allocates. The
// compiler also puts these on the line: the parameters and results of a call
// it inlined, when their address escapes, and any variable too large for the
// stack. Without this the bytes would go to whatever site shares the line.
type unseen struct {
	view *compilerView
	// known holds the heap variables that are sites, by line.
	known map[string][]token.Position
	names map[token.Position]string
	// likely holds such lines found without the compiler, in the files it
	// did not report on. dynamic holds the lines there with a call whose
	// callee SSA does not know. The compiler may know it, and inline it.
	likely, dynamic map[string]bool
}

func newUnseen(prog *load.Program, view *compilerView, g *flow.Graph, allocs map[string]*flow.AllocSite) *unseen {
	u := &unseen{view: view, known: map[string][]token.Position{}, names: map[token.Position]string{},
		likely: map[string]bool{}, dynamic: map[string]bool{}}
	for _, site := range allocs {
		if a, ok := site.Instr.(*ssa.Alloc); ok && a.Heap && a.Pos().IsValid() {
			pos := a.Parent().Prog.Fset.Position(a.Pos())
			k := lineOf(pos.Filename, pos.Line)
			u.known[k] = append(u.known[k], pos)
			u.names[pos] = a.Comment
		}
	}
	u.scanSource(prog, g)
	return u
}

// on reports whether the line of position ("file:line:column") has one. A
// dynamic call only might put one there. That is doubt enough to withhold a
// lifetime, and too little to give up the blocker of a site without one.
func (u *unseen) on(position string, lifetime bool) bool {
	m := positionRe.FindStringSubmatch(position)
	if m == nil {
		return false
	}
	line := filepath.Clean(m[1]) + ":" + m[2]
	for _, d := range u.view.byLine[line] {
		name, ok := movedName(d.Message)
		if ok && !slices.ContainsFunc(u.known[line], func(p token.Position) bool {
			return u.names[p] == name && (p.Column == d.Col || d.Col == 0)
		}) {
			return true
		}
	}
	return u.likely[line] || lifetime && u.dynamic[line]
}

// scanSource stands in for the compiler where it gave no word: it marks calls
// whose callee has a parameter or named result on the heap in SSA, and
// variables, arguments and results over the stack limit.
func (u *unseen) scanSource(prog *load.Program, g *flow.Graph) {
	if g == nil {
		return
	}
	fset := prog.SSA.Fset
	silent := map[string]bool{} // files with analysed code and no compiler's word
	mark := func(lines map[string]bool, pos token.Pos) {
		if p := fset.Position(pos); p.IsValid() && silent[filepath.Clean(p.Filename)] {
			lines[lineOf(p.Filename, p.Line)] = true
		}
	}
	exposes := map[*ssa.Function]bool{}
	for _, fn := range g.Functions {
		if file := filepath.Clean(fset.Position(fn.Pos()).Filename); fn.Pos().IsValid() && !u.view.complete[file] {
			silent[file] = true
		}
	}
	for _, fn := range g.Functions {
		if fn.Pos().IsValid() && !silent[filepath.Clean(fset.Position(fn.Pos()).Filename)] {
			continue
		}
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				call, ok := instr.(ssa.CallInstruction)
				if !ok {
					continue
				}
				c := call.Common()
				if _, builtin := c.Value.(*ssa.Builtin); builtin {
					continue
				}
				if tooLarge(c.Signature().Results()) || slices.ContainsFunc(c.Args, func(v ssa.Value) bool { return tooLarge(v.Type()) }) {
					mark(u.likely, c.Pos())
				}
				if callee := c.StaticCallee(); callee != nil {
					e, done := exposes[callee]
					if !done {
						e = exposesVariable(callee)
						exposes[callee] = e
					}
					if e {
						mark(u.likely, c.Pos())
					}
				} else if sig := c.Signature(); sig.Params().Len()+sig.Results().Len() > 0 || c.IsInvoke() {
					mark(u.dynamic, c.Pos())
				}
			}
		}
	}
	packages.Visit(prog.Packages, nil, func(p *packages.Package) {
		if p.TypesInfo == nil || !slices.ContainsFunc(p.GoFiles, func(f string) bool { return silent[filepath.Clean(f)] }) {
			return
		}
		for id, obj := range p.TypesInfo.Defs {
			if x, ok := obj.(*types.Var); ok && !x.IsField() && tooLarge(x.Type()) {
				mark(u.likely, id.Pos())
			}
		}
	})
}

// exposesVariable reports a function the compiler may inline that has a
// parameter or named result in a heap cell. Inlined, that variable belongs to
// the caller's line.
func exposesVariable(fn *ssa.Function) bool {
	if len(fn.Blocks) == 0 || fn.Recover != nil {
		return false // no body, or a deferred call, which is never inlined
	}
	sig, vars := fn.Signature, map[token.Pos]bool{}
	for _, t := range []*types.Tuple{sig.Params(), sig.Results(), types.NewTuple(sig.Recv())} {
		for i := range t.Len() {
			if x := t.At(i); x != nil && x.Pos().IsValid() {
				vars[x.Pos()] = true
			}
		}
	}
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			if a, ok := instr.(*ssa.Alloc); ok && a.Heap && vars[a.Pos()] {
				return true
			}
		}
	}
	return false
}

// tooLarge reports a type the compiler does not keep on the stack, or one
// whose size depends on a type parameter.
func tooLarge(t types.Type) bool {
	if tuple, ok := t.(*types.Tuple); ok {
		for i := range tuple.Len() {
			if tooLarge(tuple.At(i).Type()) {
				return true
			}
		}
		return false
	}
	return parametric(t) || gcSizes.Sizeof(t) > stackLimit
}

// parametric reports whether the size of t depends on a type parameter.
func parametric(t types.Type) bool {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		return parametric(u.Elem())
	case *types.Struct:
		for i := range u.NumFields() {
			if parametric(u.Field(i).Type()) {
				return true
			}
		}
	}
	return false
}

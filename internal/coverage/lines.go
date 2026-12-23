package coverage

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// Which allocations can a heap profile charge to one source line?
//
// A lifetime covers all bytes of a (function, line) key, so everything on the
// line that can allocate has to be known. This file lists, from the source,
// what a line can put on the heap. It names what it takes to be harmless and
// doubts everything else, so an unknown construct withholds a lifetime.
//
// That is an estimate and no proof. A construct listed as harmless can still
// allocate in a way nobody noticed: the compiler may add an allocation without
// a message. The line is then credited with bytes that are not its site's.
//
// The bytes of a call belong to the callee's own line, also when the compiler
// inlined it: runtime/pprof expands inlined frames and the innermost one is
// the leaf (appendLocsForStack in runtime/pprof/proto.go). They belong to the
// caller's line in these cases:
//
//   - The callee is in package runtime or internal/runtime. writeHeapProto
//     (runtime/pprof/protomem.go) drops every leading frame whose name starts
//     with "runtime." or "internal/runtime/". That covers what the compiler
//     calls on its own: append, map writes, conversions, channel operations,
//     select, go and defer, dynamic type checks, and the panics that allocate
//     their value, such as an index out of range.
//   - The callee is a wrapper made by the compiler: for a method called through
//     an interface or as a value, and for a deferred or spawned call with
//     arguments. tracebackPCs (runtime/traceback.go) leaves out a frame marked
//     FuncIDWrapper unless it called a panic function.
//   - A parameter, receiver or result of an inlined callee moved to the heap.
//     The compiler declares it at the call, in the caller's (or the wrapper's)
//     frame. A local of the callee keeps the callee's frame.
//   - The callee has no Go body. Assembly can jump to the runtime without a
//     frame of its own.
//   - A slice built by s = append(s, ...) leaves its variable. See whole.
//   - Another line's small object shares a block that this line opened. See
//     tinyBlock.
//
// A deferred wrapper also runs on top of whatever line panicked, in any
// function below the defer. See mayPanic and deferDoubt.
type inventory struct {
	prog *load.Program
	view *compilerView
	// sites are the allocations the analysis knows, by position.
	sites    map[token.Position][]int
	files    map[string]*packages.Package
	packages map[*types.Package]*pkgSyntax
	scanned  map[string]map[int]*lineFacts
	callees  map[*types.Func]*doubt
	// tiny holds the sites with a sampled block that several small objects
	// may share.
	tiny     map[int]bool
	deferred *string
	goroot   string
	// instances says why the source of a generic function may run with type
	// arguments that no site is about, or returns "".
	instances func(*flow.AllocSite) string
	allocs    []*flow.AllocSite
}

// lineFacts is what the statements that touch one line can allocate.
type lineFacts struct {
	ops    []lineOp
	doubts []doubt
	// mayPanic: something on the line can panic in the runtime.
	mayPanic bool
}

// lineOp is an allocation that must be a site of the analysis.
type lineOp struct {
	at       token.Position // of the site
	reported token.Position // where the compiler's message about it is
	variable string         // the variable's name, or ""
	prefix   string         // how the message starts, for an operation
}

// doubt is something that may allocate on a line and is no site.
type doubt struct {
	why string
	// variable: a variable of its own, which has nothing to do with the
	// site beside it, rather than an operation that may allocate too.
	variable bool
}

// pkgSyntax is what the line rule needs to know about one package.
type pkgSyntax struct {
	pkg   *packages.Package
	decls map[*types.Func]*ast.FuncDecl
	// moves holds the variables that the compiler may move to the heap.
	moves  map[*types.Var]bool
	defers []*ast.DeferStmt
	// grown holds the slice variables s of a statement s = append(s, ...).
	grown map[*types.Var]bool
	// values holds the functions and methods that are not called where they
	// are named, with the interface type's method for a method of one. The
	// signatures are the types they have there: a method expression takes the
	// receiver as its first parameter.
	values map[*types.Func][]*types.Signature
	// literals holds the types of the function literals whose parameters or
	// results may be on the heap.
	literals []*types.Signature
	// renamed holds the functions that a //go:linkname directive gives a name
	// in the runtime.
	renamed map[string]bool
	// redirected: a //line directive maps two places to one position.
	redirected bool
}

func newInventory(prog *load.Program, view *compilerView, sites []*flow.AllocSite, instances func(*flow.AllocSite) string) *inventory {
	v := &inventory{prog: prog, view: view, allocs: sites, instances: instances, sites: map[token.Position][]int{}, files: map[string]*packages.Package{},
		packages: map[*types.Package]*pkgSyntax{},
		scanned:  map[string]map[int]*lineFacts{}, callees: map[*types.Func]*doubt{}}
	for i, s := range sites {
		if s != nil && s.Instr != nil && s.Instr.Pos().IsValid() {
			p := key(prog.SSA.Fset.PositionFor(s.Instr.Pos(), false))
			v.sites[p] = append(v.sites[p], i)
		}
	}
	packages.Visit(prog.Packages, nil, func(p *packages.Package) {
		for _, f := range p.Syntax {
			v.files[filepath.Clean(p.Fset.PositionFor(f.Package, false).Filename)] = p
		}
	})
	return v
}

// key drops the byte offset, which a position read elsewhere does not have.
func key(p token.Position) token.Position {
	return token.Position{Filename: filepath.Clean(p.Filename), Line: p.Line, Column: p.Column}
}

// line returns what a line can allocate, or nil if its source is not known.
func (v *inventory) line(file string, line int) *lineFacts {
	lines, ok := v.scanned[file]
	if !ok {
		lines = v.scan(file)
		v.scanned[file] = lines
	}
	return lines[line]
}

// maxLine is the last line number the compiler records (cmd/internal/src,
// lineMax). All later lines share it.
const maxLine = 1<<20 - 2

// account returns the sites that made the bytes profiled on the line of site,
// or why that is not known. All of them must then agree before any is
// credited.
func (v *inventory) account(site *flow.AllocSite) (sites []int, unknown []string) {
	var f *lineFacts
	var at token.Position
	if site != nil && site.Instr != nil && site.Instr.Pos().IsValid() {
		at = key(v.prog.SSA.Fset.PositionFor(site.Instr.Pos(), false))
		f = v.line(at.Filename, at.Line)
	}
	if f == nil {
		return nil, []string{"the source of the line was not read"}
	}
	say := func(why string) { unknown = appendNew(unknown, why) }
	for _, d := range f.doubts {
		say(d.why)
	}
	if v.syntax(v.files[at.Filename]).redirected {
		say("a //line directive")
	}
	if at.Line >= maxLine {
		say("line number beyond what the compiler records")
	}
	found := false
	for _, op := range f.ops {
		found = found || op.at == at
		here := v.sites[op.at]
		if len(here) == 0 {
			say("an allocation that was not analysed")
		}
		for _, i := range here {
			if slices.Contains(sites, i) {
				continue
			}
			sites = append(sites, i)
			if free := pointerFree(v.allocs[i]); v.tiny[i] && (free == nil || *free) {
				say("an object that may share a 16-byte block with others")
			}
			// The profile drops type arguments, so every instance has this key.
			if generic(v.allocs[i].Instr.Parent()) {
				if why := v.instances(v.allocs[i]); why != "" {
					say(why)
				}
			}
		}
	}
	if !found {
		say("an allocation the source does not show")
	}
	for _, d := range v.view.byLine[lineOf(at.Filename, at.Line)] {
		if d.Kind == EscapeHeap && (d.Col == 0 || !slices.ContainsFunc(f.ops, func(op lineOp) bool { return op.explains(d) })) {
			say("a compiler message about something else")
		}
	}
	if len(unknown) == 0 && f.mayPanic {
		if why := v.deferDoubt(); why != "" {
			say(why)
		}
	}
	return sites, unknown
}

// foreign reports a line that holds a heap variable which is no site: that
// much is needed to take even bytes without a lifetime away from the site
// beside it. Only the compiler's message is certain, so the source decides
// only where there is none.
func (v *inventory) foreign(file string, line int) bool {
	f := v.line(file, line)
	for _, d := range v.view.byLine[lineOf(file, line)] {
		if name, ok := movedName(d.Message); ok && (f == nil || !slices.ContainsFunc(f.ops, func(op lineOp) bool {
			return op.explains(d) || d.Col == 0 && op.variable == name
		})) {
			return true
		}
	}
	return f != nil && !v.view.complete[file] && slices.ContainsFunc(f.doubts, func(d doubt) bool { return d.variable })
}

func (op lineOp) explains(d EscapeDiagnostic) bool {
	if op.reported.Column != d.Col || op.reported.Line != d.Line {
		return false
	}
	if name, ok := movedName(d.Message); ok {
		return op.variable == name
	}
	return op.variable == "" && strings.HasPrefix(d.Message, op.prefix)
}

// syntax reads p once.
func (v *inventory) syntax(p *packages.Package) *pkgSyntax {
	if p == nil || p.Types == nil || p.TypesInfo == nil {
		return &pkgSyntax{redirected: true}
	}
	if s := v.packages[p.Types]; s != nil {
		return s
	}
	s := &pkgSyntax{pkg: p, decls: map[*types.Func]*ast.FuncDecl{}, moves: map[*types.Var]bool{}, grown: map[*types.Var]bool{}, values: map[*types.Func][]*types.Signature{}, renamed: map[string]bool{}}
	v.packages[p.Types] = s
	var lits []*ast.FuncLit
	for _, f := range p.Syntax {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				if fn, ok := p.TypesInfo.Defs[fd.Name].(*types.Func); ok {
					s.decls[fn] = fd
				}
			}
		}
		for _, g := range f.Comments {
			for _, c := range g.List {
				if strings.HasPrefix(c.Text, "//line ") || strings.HasPrefix(c.Text, "/*line ") {
					s.redirected = true
				}
				if f := strings.Fields(c.Text); f[0] == "//go:linkname" && len(f) > 2 && inRuntime(f[2][:max(0, strings.LastIndex(f[2], "."))]) {
					s.renamed[f[1]] = true
				}
			}
		}
		movable(p.TypesInfo, f, s.moves)
		// called holds the names that are the target of a call.
		called := map[*ast.Ident]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.DeferStmt:
				s.defers = append(s.defers, n)
			case *ast.CallExpr:
				switch fun := ast.Unparen(n.Fun).(type) {
				case *ast.Ident:
					called[fun] = true
				case *ast.SelectorExpr:
					called[fun.Sel] = true
				}
			case *ast.SelectorExpr:
				if x := p.TypesInfo.Selections[n]; x != nil && x.Kind() == types.MethodExpr && !called[n.Sel] {
					if sig, ok := x.Type().(*types.Signature); ok {
						fn := x.Obj().(*types.Func).Origin()
						s.values[fn] = append(s.values[fn], sig)
					}
				}
			case *ast.Ident:
				if fn, ok := p.TypesInfo.Uses[n].(*types.Func); ok && !called[n] {
					fn = fn.Origin()
					s.values[fn] = append(s.values[fn], fn.Signature())
				}
			case *ast.FuncLit:
				lits = append(lits, n)
			case *ast.AssignStmt:
				for i, e := range n.Lhs {
					if len(n.Lhs) == len(n.Rhs) {
						if x := appended(p.TypesInfo, e, n.Rhs[i]); x != nil {
							s.grown[x] = true
						}
					}
				}
			}
			return true
		})
	}
	for _, l := range lits {
		if sig, ok := p.TypesInfo.TypeOf(l).(*types.Signature); ok && v.exposes(s, sig) {
			s.literals = append(s.literals, sig)
		}
	}
	return s
}

// appended returns the variable x of an assignment x = append(x, ...), or nil.
func appended(info *types.Info, lhs, rhs ast.Expr) *types.Var {
	to, ok := ast.Unparen(lhs).(*ast.Ident)
	if !ok {
		return nil
	}
	call, ok := ast.Unparen(rhs).(*ast.CallExpr)
	if !ok || len(call.Args) == 0 || !info.Types[ast.Unparen(call.Fun)].IsBuiltin() {
		return nil
	}
	fun, ok := ast.Unparen(call.Fun).(*ast.Ident)
	from, isName := ast.Unparen(call.Args[0]).(*ast.Ident)
	if !ok || fun.Name != "append" || !isName || info.ObjectOf(from) != info.ObjectOf(to) {
		return nil
	}
	x, _ := info.ObjectOf(to).(*types.Var)
	return x
}

// movable adds the variables of f that the compiler may move to the heap: the
// address is taken, or a closure shares them. A closure copies a variable of
// at most 128 bytes that is never assigned again (flowClosure and reassigned in
// cmd/compile/internal/escape).
func movable(info *types.Info, f *ast.File, out map[*types.Var]bool) {
	home := map[types.Object]ast.Node{}
	captured, assigned := map[*types.Var]bool{}, map[*types.Var]bool{}
	local := func(id *ast.Ident) *types.Var {
		x, _ := info.ObjectOf(id).(*types.Var)
		if x == nil || x.IsField() || x.Pkg() != nil && x.Parent() == x.Pkg().Scope() {
			return nil
		}
		return x
	}
	// root is the variable whose storage e names.
	var root func(e ast.Expr) *types.Var
	root = func(e ast.Expr) *types.Var {
		switch e := e.(type) {
		case *ast.Ident:
			return local(e)
		case *ast.ParenExpr:
			return root(e.X)
		case *ast.SelectorExpr:
			if s := info.Selections[e]; s != nil && !isPointer(info.TypeOf(e.X)) {
				return root(e.X)
			}
		case *ast.IndexExpr:
			if isArray(info.TypeOf(e.X)) {
				return root(e.X)
			}
		}
		return nil
	}
	mark := func(m map[*types.Var]bool, e ast.Expr) {
		if x := root(e); x != nil {
			m[x] = true
		}
	}
	var visit func(n ast.Node, fn ast.Node)
	inspect := func(n ast.Node, fn ast.Node) {
		ast.Inspect(n, func(m ast.Node) bool {
			if m == nil || m == n {
				return true
			}
			visit(m, fn)
			return false
		})
	}
	visit = func(n ast.Node, fn ast.Node) {
		if o := info.Implicits[n]; o != nil { // of a type switch
			home[o] = fn
			if x, ok := o.(*types.Var); ok {
				assigned[x] = true
			}
		}
		switch n := n.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			inspect(n, n)
			return
		case *ast.FuncType:
			// A return assigns the results once the function is inlined.
			if n.Results != nil {
				for _, f := range n.Results.List {
					for _, id := range f.Names {
						mark(assigned, id)
					}
				}
			}
		case *ast.RangeStmt:
			// The body of a range over a function is a closure.
			body := fn
			if t := info.TypeOf(n.X); t != nil {
				if _, ok := t.Underlying().(*types.Signature); ok || isTypeParam(t) {
					body = n
				}
			}
			for _, e := range []ast.Expr{n.Key, n.Value} {
				if e != nil {
					mark(assigned, e) // the compiler counts each iteration
					visit(e, body)
				}
			}
			visit(n.X, fn)
			visit(n.Body, body)
			return
		case *ast.Ident:
			if o := info.Defs[n]; o != nil {
				home[o] = fn
			} else if x := local(n); x != nil {
				if h, known := home[x]; !known || h != fn {
					captured[x] = true
				}
			}
		case *ast.AssignStmt:
			for _, e := range n.Lhs {
				if id, ok := e.(*ast.Ident); !ok || info.Defs[id] == nil {
					mark(assigned, e)
				}
			}
		case *ast.IncDecStmt:
			mark(assigned, n.X)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				mark(out, n.X)
			}
		case *ast.SliceExpr:
			if isArray(info.TypeOf(n.X)) {
				mark(out, n.X)
			}
		case *ast.SelectorExpr:
			// x.M() takes the address of x when M has a pointer receiver.
			if s := info.Selections[n]; s != nil && s.Kind() == types.MethodVal && !isPointer(info.TypeOf(n.X)) && isPointer(s.Obj().(*types.Func).Signature().Recv().Type()) {
				mark(out, n.X)
			}
		}
		inspect(n, fn)
	}
	visit(f, nil)
	for x := range captured {
		if assigned[x] || parametric(x.Type()) || gcSizes.Sizeof(x.Type()) > copiedLimit {
			out[x] = true
		}
	}
}

func isPointer(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Pointer)
	return ok
}

// isArray reports an array, or a type parameter that may stand for one.
func isArray(t types.Type) bool {
	if t == nil || isTypeParam(t) {
		return true
	}
	_, ok := t.Underlying().(*types.Array)
	return ok
}

func isTypeParam(t types.Type) bool {
	_, ok := types.Unalias(t).(*types.TypeParam)
	return ok
}

// quiet reports a variable that the compiler keeps off the heap by its silence.
func (v *inventory) quiet(p *packages.Package, x *types.Var) bool {
	return v.view.silent(p.PkgPath, p.Fset.PositionFor(x.Pos(), false).Filename, x.Name())
}

// harmless are functions of package runtime that allocate nothing.
var harmless = map[string]bool{"KeepAlive": true, "UnlockOSThread": true}

// callee says why a direct call of fn may put bytes on the caller's line, or
// returns nil.
func (v *inventory) callee(fn *types.Func) *doubt {
	fn = fn.Origin()
	if d, ok := v.callees[fn]; ok {
		return d
	}
	d := v.calleeDoubt(fn)
	v.callees[fn] = d
	return d
}

func (v *inventory) calleeDoubt(fn *types.Func) *doubt {
	sig := fn.Signature()
	if fn.Pkg() == nil {
		return &doubt{why: "a call to a function without source"}
	}
	path := fn.Pkg().Path()
	if path == "runtime" && harmless[fn.Name()] {
		return nil
	}
	if inRuntime(path) {
		return &doubt{why: "a call into the runtime, which the profile hides"}
	}
	var s *pkgSyntax
	if s = v.packages[fn.Pkg()]; s == nil {
		packages.Visit(v.prog.Packages, func(p *packages.Package) bool {
			if p.Types == fn.Pkg() {
				s = v.syntax(p)
			}
			return s == nil
		}, nil)
	}
	if s == nil || s.decls[fn] == nil {
		return &doubt{why: "a call to a function without source"}
	}
	if s.renamed[fn.Name()] {
		return &doubt{why: "a call into the runtime, which the profile hides"}
	}
	if s.decls[fn].Body == nil {
		if v.standard(s.pkg) {
			return nil // runtime Go code under this function's name, or assembly that allocates nothing
		}
		return &doubt{why: "a call to a function without a Go body"}
	}
	if sig.TypeParams().Len()+sig.RecvTypeParams().Len() > 0 {
		return &doubt{why: "a call to a generic function", variable: v.exposes(s, sig)}
	}
	if v.exposes(s, sig) {
		return &doubt{why: "a call whose parameter or result can move to the heap", variable: true}
	}
	return nil
}

// standard reports a package of the standard library: its source is next to
// that of package runtime, which every program contains.
func (v *inventory) standard(p *packages.Package) bool {
	if v.goroot == "" {
		packages.Visit(v.prog.Packages, nil, func(p *packages.Package) {
			if p.PkgPath == "runtime" && len(p.GoFiles) > 0 {
				v.goroot = filepath.Dir(filepath.Dir(p.GoFiles[0])) + string(filepath.Separator)
			}
		})
	}
	return v.goroot != "" && len(p.GoFiles) > 0 && strings.HasPrefix(p.GoFiles[0], v.goroot)
}

// exposes reports a function with a receiver, parameter or result that may be
// on the heap. Inlined, that variable belongs to the caller's line.
func (v *inventory) exposes(s *pkgSyntax, sig *types.Signature) bool {
	for _, t := range []*types.Tuple{sig.Params(), sig.Results(), types.NewTuple(sig.Recv())} {
		for i := range t.Len() {
			if x := t.At(i); x != nil && (tooLarge(x.Type()) || s.moves[x] && !v.quiet(s.pkg, x)) {
				return true
			}
		}
	}
	return false
}

// deferDoubt names a deferred call that can allocate in a frame the profile
// leaves out. It runs on top of whatever line panicked, and that line is
// charged. "" if the program has none. Package runtime is not looked at: a
// panic of the program does not run its deferred calls.
func (v *inventory) deferDoubt() string {
	if v.deferred != nil {
		return *v.deferred
	}
	why := ""
	v.deferred = &why
	var all []*pkgSyntax
	packages.Visit(v.prog.Packages, nil, func(p *packages.Package) {
		if p.TypesInfo != nil && !inRuntime(p.PkgPath) {
			all = append(all, v.syntax(p))
		}
	})
	// What a call that names no function may reach: a method that allocates in
	// its wrapper, through an interface or as a value, or a function or a
	// literal with a parameter that moves to the heap. The compiler inlines
	// the target of a variable that has only one.
	var methods []*types.Func
	var values []*types.Signature
	for _, s := range all {
		for fn := range s.decls {
			if fn.Signature().Recv() != nil && v.callee(fn) != nil {
				methods = append(methods, fn)
			}
		}
	}
	for _, s := range all {
		values = append(values, s.literals...)
		for fn, sigs := range s.values {
			recv := fn.Signature().Recv()
			if recv == nil {
				if v.callee(fn) != nil {
					values = append(values, sigs...)
				}
				continue
			}
			for _, m := range methods {
				if m == fn || types.IsInterface(recv.Type()) && m.Name() == fn.Name() {
					values = append(values, sigs...)
				}
			}
		}
	}
	for _, s := range all {
		for _, d := range s.defers {
			if v.wrapperAllocates(s, d.Call, methods, values) {
				why = "a deferred call that may allocate on the line of a panic (" + s.pkg.PkgPath + ", " + filepath.Base(s.pkg.Fset.Position(d.Pos()).String()) + ")"
				return why
			}
		}
	}
	return why
}

// wrapperAllocates reports whether the deferred call may allocate in a wrapper.
func (v *inventory) wrapperAllocates(s *pkgSyntax, call *ast.CallExpr, methods []*types.Func, values []*types.Signature) bool {
	info, fun := s.pkg.TypesInfo, ast.Unparen(call.Fun)
	sig, _ := under(info.TypeOf(fun)).(*types.Signature)
	if _, ok := fun.(*ast.FuncLit); ok && sig != nil {
		return v.exposes(s, sig)
	}
	if id, ok := fun.(*ast.Ident); ok && info.Types[fun].IsBuiltin() {
		return !slices.Contains([]string{"close", "copy", "delete", "print", "println", "recover"}, id.Name)
	}
	if fn := typeutil.StaticCallee(info, call); fn != nil {
		return v.callee(fn) != nil
	}
	if sig == nil {
		return true
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok && info.Selections[sel] != nil && info.Selections[sel].Kind() == types.MethodVal {
		iface, ok := under(info.Selections[sel].Recv()).(*types.Interface)
		return slices.ContainsFunc(methods, func(m *types.Func) bool {
			if m.Name() != sel.Sel.Name {
				return false
			}
			recv := m.Signature().Recv().Type()
			if p, ok := recv.(*types.Pointer); ok {
				recv = p.Elem()
			}
			// An embedding type may have the methods this one lacks, and a type
			// with parameters may have them for some arguments.
			_, isStruct := under(recv).(*types.Struct)
			return !ok || isStruct && alike(sig, m.Signature()) || types.Implements(types.NewPointer(recv), iface)
		})
	}
	return slices.ContainsFunc(values, func(s *types.Signature) bool { return alike(sig, s) })
}

// alike reports whether a value of type a can be a function of type b. A type
// parameter stands for every type that its constraint allows.
func alike(a, b *types.Signature) bool {
	return a.Variadic() == b.Variadic() && alikeTuple(a.Params(), b.Params()) && alikeTuple(a.Results(), b.Results())
}

func alikeTuple(a, b *types.Tuple) bool {
	if a.Len() != b.Len() {
		return false
	}
	for i := range a.Len() {
		if !alikeType(a.At(i).Type(), b.At(i).Type()) {
			return false
		}
	}
	return true
}

func alikeType(a, b types.Type) bool {
	a, b = types.Unalias(a), types.Unalias(b)
	if _, ok := a.(*types.TypeParam); !ok {
		a, b = b, a
	}
	if p, ok := a.(*types.TypeParam); ok {
		c, ok := p.Constraint().Underlying().(*types.Interface)
		return !ok || mentionsTypeParam(b) || mentionsTypeParam(c) || types.Satisfies(b, c)
	}
	switch a := a.(type) {
	case *types.Pointer:
		b, ok := b.(*types.Pointer)
		return ok && alikeType(a.Elem(), b.Elem())
	case *types.Slice:
		b, ok := b.(*types.Slice)
		return ok && alikeType(a.Elem(), b.Elem())
	case *types.Array:
		b, ok := b.(*types.Array)
		return ok && a.Len() == b.Len() && alikeType(a.Elem(), b.Elem())
	case *types.Chan:
		b, ok := b.(*types.Chan)
		return ok && a.Dir() == b.Dir() && alikeType(a.Elem(), b.Elem())
	case *types.Map:
		b, ok := b.(*types.Map)
		return ok && alikeType(a.Key(), b.Key()) && alikeType(a.Elem(), b.Elem())
	case *types.Signature:
		b, ok := b.(*types.Signature)
		return ok && alike(a, b)
	case *types.Named:
		b, ok := b.(*types.Named)
		if !ok || a.Obj() != b.Obj() || a.TypeArgs().Len() != b.TypeArgs().Len() {
			return false
		}
		for i := range a.TypeArgs().Len() {
			if !alikeType(a.TypeArgs().At(i), b.TypeArgs().At(i)) {
				return false
			}
		}
		return true
	}
	// Types without a name that hold a type parameter inside are not compared.
	return types.Identical(a, b) || mentionsTypeParam(a) || mentionsTypeParam(b)
}

// mentionsTypeParam reports a type written with a type parameter. An unknown
// kind of type does.
func mentionsTypeParam(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.Basic:
		return false
	case *types.Named:
		for a := range t.TypeArgs().Types() {
			if mentionsTypeParam(a) {
				return true
			}
		}
		return false
	case *types.Map:
		return mentionsTypeParam(t.Key()) || mentionsTypeParam(t.Elem())
	case interface{ Elem() types.Type }:
		return mentionsTypeParam(t.Elem())
	case *types.Tuple:
		return slices.ContainsFunc(slices.Collect(t.Variables()), func(v *types.Var) bool { return mentionsTypeParam(v.Type()) })
	case *types.Signature:
		return mentionsTypeParam(t.Params()) || mentionsTypeParam(t.Results())
	case *types.Struct:
		return slices.ContainsFunc(slices.Collect(t.Fields()), func(v *types.Var) bool { return mentionsTypeParam(v.Type()) })
	case *types.Union:
		for i := range t.Len() {
			if mentionsTypeParam(t.Term(i).Type()) {
				return true
			}
		}
		return false
	case *types.Interface:
		for m := range t.ExplicitMethods() {
			if mentionsTypeParam(m.Signature()) {
				return true
			}
		}
		return slices.ContainsFunc(slices.Collect(t.EmbeddedTypes()), mentionsTypeParam)
	}
	return true
}

func inRuntime(path string) bool {
	return path == "runtime" || strings.HasPrefix(path, "runtime.") || strings.HasPrefix(path+"/", "internal/runtime/")
}

// scan reads one file.
func (v *inventory) scan(file string) map[int]*lineFacts {
	p := v.files[file]
	if p == nil || p.TypesInfo == nil {
		return nil
	}
	w := &lineScan{v: v, s: v.syntax(p), info: p.TypesInfo, fset: p.Fset, lines: map[int]*lineFacts{}}
	for _, f := range p.Syntax {
		if filepath.Clean(p.Fset.PositionFor(f.Package, false).Filename) != file {
			continue
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if fn, ok := p.TypesInfo.Defs[d.Name].(*types.Func); ok {
					w.function(d.Pos(), d.Recv, d.Type, d.Body, fn.Signature())
				}
			case *ast.GenDecl:
				w.decl(d, scope{})
			}
		}
	}
	return w.lines
}

type lineScan struct {
	v     *inventory
	s     *pkgSyntax
	info  *types.Info
	fset  *token.FileSet
	lines map[int]*lineFacts
}

// scope is what a statement needs to know about its function.
type scope struct {
	defers  bool         // the function defers a call
	results *types.Tuple // of the function
	doubt   string       // holds for every statement of the function
}

func (w *lineScan) at(p token.Pos) token.Position { return key(w.fset.PositionFor(p, false)) }

// unit is a part of the source whose operations the compiler may charge to any
// of its lines: a simple statement, or the header of a compound one.
type unit struct {
	*lineScan
	facts lineFacts
	lits  []*ast.FuncLit
}

func (u *unit) doubt(why string)    { u.facts.doubts = append(u.facts.doubts, doubt{why: why}) }
func (u *unit) variable(why string) { u.facts.doubts = append(u.facts.doubts, doubt{why, true}) }

// unit reads a part from start to end with read, and then the function
// literals inside it.
func (w *lineScan) unit(sc scope, start, end token.Pos, read func(u *unit)) {
	u := &unit{lineScan: w}
	if sc.doubt != "" {
		u.doubt(sc.doubt)
	}
	read(u)
	inside := func(line int) bool {
		return slices.ContainsFunc(u.lits, func(l *ast.FuncLit) bool {
			return w.at(l.Body.Lbrace).Line < line && line < w.at(l.Body.Rbrace).Line
		})
	}
	for line := w.at(start).Line; line <= w.at(end).Line; line++ {
		if inside(line) {
			continue // the body's own statements say what is there
		}
		f := w.lines[line]
		if f == nil {
			f = &lineFacts{}
			w.lines[line] = f
		}
		f.ops = append(f.ops, u.facts.ops...)
		f.doubts = append(f.doubts, u.facts.doubts...)
		f.mayPanic = f.mayPanic || u.facts.mayPanic
	}
	for _, l := range u.lits {
		if sig, ok := w.info.TypeOf(l).(*types.Signature); ok {
			w.function(l.Pos(), nil, l.Type, l.Body, sig)
		}
	}
}

func (w *lineScan) function(start token.Pos, recv *ast.FieldList, t *ast.FuncType, body *ast.BlockStmt, sig *types.Signature) {
	if body == nil {
		return
	}
	sc := scope{results: sig.Results()}
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.DeferStmt); ok {
			sc.defers = true
		}
		_, nested := n.(*ast.FuncLit)
		return !nested
	})
	w.unit(sc, start, body.Lbrace, func(u *unit) {
		for _, l := range []*ast.FieldList{recv, t.Params, t.Results} {
			if l == nil {
				continue
			}
			for _, f := range l.List {
				for _, id := range f.Names {
					u.declare(id)
				}
			}
		}
	})
	w.block(body.List, sc)
	if sc.defers {
		w.unit(sc, body.Rbrace, body.Rbrace, func(u *unit) { u.doubt(returnsWithDefers) })
	}
}

// returnsWithDefers: the deferred calls run here, and a wrapper among them has
// no frame of its own.
const returnsWithDefers = "a return from a function that defers calls"

func (w *lineScan) block(list []ast.Stmt, sc scope) {
	for _, s := range list {
		w.stmt(s, sc)
	}
}

func (w *lineScan) decl(d *ast.GenDecl, sc scope) {
	if d.Tok != token.VAR {
		return
	}
	for _, sp := range d.Specs {
		s := sp.(*ast.ValueSpec)
		w.unit(sc, s.Pos(), s.End(), func(u *unit) {
			var lhs []ast.Expr
			for _, id := range s.Names {
				u.declare(id)
				lhs = append(lhs, id)
			}
			u.assign(lhs, s.Values)
		})
	}
}

func (w *lineScan) stmt(s ast.Stmt, sc scope) {
	whole := func(read func(u *unit)) { w.unit(sc, s.Pos(), s.End(), read) }
	header := func(body *ast.BlockStmt, read func(u *unit)) { w.unit(sc, s.Pos(), body.Lbrace, read) }
	switch s := s.(type) {
	case nil, *ast.EmptyStmt, *ast.BranchStmt:
	case *ast.BlockStmt:
		w.block(s.List, sc)
	case *ast.LabeledStmt:
		w.stmt(s.Stmt, sc)
	case *ast.DeclStmt:
		w.decl(s.Decl.(*ast.GenDecl), sc)
	case *ast.ExprStmt, *ast.AssignStmt, *ast.IncDecStmt:
		whole(func(u *unit) { u.simple(s) })
	case *ast.ReturnStmt:
		whole(func(u *unit) {
			if sc.defers {
				u.doubt(returnsWithDefers)
			}
			if len(s.Results) == 0 {
				for x := range sc.results.Variables() {
					u.whole(x)
				}
			}
			u.pass(s.Results, sc.results, false)
		})
	case *ast.IfStmt:
		header(s.Body, func(u *unit) { u.simple(s.Init); u.expr(s.Cond) })
		w.block(s.Body.List, sc)
		w.stmt(s.Else, sc)
	case *ast.ForStmt:
		header(s.Body, func(u *unit) { u.simple(s.Init); u.expr(s.Cond); u.simple(s.Post) })
		w.block(s.Body.List, sc)
	case *ast.RangeStmt:
		inner := sc
		header(s.Body, func(u *unit) {
			u.expr(s.X)
			switch t := under(u.info.TypeOf(s.X)).(type) {
			case *types.Basic, *types.Slice, *types.Array:
			case *types.Pointer:
				u.facts.mayPanic = true
			default:
				u.doubt("a range over a map, a channel or a function")
				if _, ok := t.(*types.Signature); ok || t == nil || isTypeParam(u.info.TypeOf(s.X)) {
					inner.doubt = "the body of a range over a function"
				}
			}
			for _, e := range []ast.Expr{s.Key, s.Value} {
				if e == nil {
					continue
				}
				if id, ok := e.(*ast.Ident); ok && s.Tok == token.DEFINE {
					u.declare(id)
				} else {
					u.target(e)
					u.boxes(u.info.TypeOf(e))
				}
			}
		})
		w.block(s.Body.List, inner)
	case *ast.SwitchStmt:
		header(s.Body, func(u *unit) { u.simple(s.Init); u.expr(s.Tag); u.compared(s.Tag) })
		for _, c := range s.Body.List {
			c := c.(*ast.CaseClause)
			w.unit(sc, c.Pos(), c.Colon, func(u *unit) {
				for _, e := range c.List {
					u.expr(e)
					u.compared(s.Tag)
					u.compared(e)
				}
			})
			w.block(c.Body, sc)
		}
	case *ast.TypeSwitchStmt:
		header(s.Body, func(u *unit) { u.simple(s.Init); u.simple(s.Assign); u.doubt("a dynamic type check") })
		for _, c := range s.Body.List {
			c := c.(*ast.CaseClause)
			w.unit(sc, c.Pos(), c.Colon, func(u *unit) {
				if x, ok := u.info.Implicits[c].(*types.Var); ok && (tooLarge(x.Type()) || u.s.moves[x] && !u.v.quiet(u.s.pkg, x)) {
					u.variable("the variable of a type switch")
				}
			})
			w.block(c.Body, sc)
		}
	case *ast.SelectStmt:
		header(s.Body, func(u *unit) { u.doubt("a channel operation") })
		for _, c := range s.Body.List {
			c := c.(*ast.CommClause)
			w.unit(sc, c.Pos(), c.Colon, func(u *unit) { u.doubt("a channel operation"); u.simple(c.Comm) })
			w.block(c.Body, sc)
		}
	default: // go, defer, send
		whole(func(u *unit) { u.simple(s) })
	}
}

// simple reads a statement without a body.
func (u *unit) simple(s ast.Stmt) {
	switch s := s.(type) {
	case nil:
	case *ast.ExprStmt:
		u.expr(s.X)
	case *ast.IncDecStmt:
		u.target(s.X)
	case *ast.AssignStmt:
		if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
			u.target(s.Lhs[0])
			u.expr(s.Rhs[0])
			u.operator(s.Tok, s.Lhs[0], s.Rhs[0])
			return
		}
		for _, e := range s.Lhs {
			if id, ok := e.(*ast.Ident); ok && u.info.Defs[id] != nil {
				u.declare(id)
			} else {
				u.target(e)
			}
		}
		u.assign(s.Lhs, s.Rhs)
	case *ast.SendStmt:
		u.doubt("a channel operation")
		u.expr(s.Chan)
		u.expr(s.Value)
	case *ast.GoStmt:
		u.doubt("a go statement")
		u.expr(s.Call)
	case *ast.DeferStmt:
		u.doubt("a defer statement")
		u.expr(s.Call)
	default:
		u.doubt("a statement of an unknown kind")
	}
}

// target reads the left side of an assignment.
func (u *unit) target(e ast.Expr) {
	u.operand(e)
	if ix, ok := ast.Unparen(e).(*ast.IndexExpr); ok {
		if _, ok := under(u.info.TypeOf(ix.X)).(*types.Map); ok {
			u.doubt("a map write")
		}
	}
}

// declare reads the declaration of a variable.
func (u *unit) declare(id *ast.Ident) {
	x, _ := u.info.Defs[id].(*types.Var)
	switch {
	case x == nil:
	case tooLarge(x.Type()):
		u.variable("a variable too large for the stack")
	case u.s.moves[x] && !u.v.quiet(u.s.pkg, x):
		at := u.at(id.Pos())
		if len(u.v.sites[at]) == 0 {
			u.variable("a variable that can move to the heap")
			return
		}
		u.facts.ops = append(u.facts.ops, lineOp{at: at, reported: at, variable: id.Name})
	}
}

func (u *unit) operation(site, reported token.Pos, prefix string) {
	u.facts.ops = append(u.facts.ops, lineOp{at: u.at(site), reported: u.at(reported), prefix: prefix})
}

// assign reads the right side of an assignment or declaration.
func (u *unit) assign(lhs, rhs []ast.Expr) {
	for _, e := range rhs {
		u.expr(e)
	}
	for i, l := range lhs {
		switch t := u.info.TypeOf(l); {
		case len(rhs) == len(lhs):
			u.converted(rhs[i], t)
		case len(rhs) == 1:
			if tuple, ok := u.info.TypeOf(rhs[0]).(*types.Tuple); ok && i < tuple.Len() {
				u.boxed(tuple.At(i).Type(), t)
			} else {
				u.boxes(t) // the value of v, ok = m[k] and its like
			}
		}
	}
}

const boxing = "a conversion to an interface"

// converted reads the implicit conversion of e to t.
func (u *unit) converted(e ast.Expr, t types.Type) {
	if tv, ok := u.info.Types[e]; ok && !tv.IsNil() {
		u.boxed(tv.Type, t)
	}
}

func (u *unit) boxed(from, to types.Type) {
	if from == nil || to == nil || types.Identical(from, to) {
		return
	}
	u.boxes(to)
}

func (u *unit) boxes(t types.Type) {
	if t != nil && types.IsInterface(t) {
		u.doubt(boxing)
	}
}

// pass reads the values given to parameters or results of the types in to.
func (u *unit) pass(values []ast.Expr, to *types.Tuple, variadic bool) {
	for _, e := range values {
		u.expr(e)
	}
	if len(values) == 1 && to.Len() != 1 {
		if tuple, ok := u.info.TypeOf(values[0]).(*types.Tuple); ok {
			if variadic {
				u.doubt("an argument array")
				return
			}
			for i := range min(tuple.Len(), to.Len()) {
				u.boxed(tuple.At(i).Type(), to.At(i).Type())
			}
			return
		}
	}
	if variadic {
		// Without an argument for the last parameter there is no array.
		if len(values) >= to.Len() {
			u.doubt("an argument array")
		}
		values = values[:min(len(values), to.Len()-1)]
	}
	for i, e := range values {
		if i < to.Len() {
			u.converted(e, to.At(i).Type())
		}
	}
}

func under(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return t.Underlying()
}

// dynamic reports a type that holds an interface, or whose operations are not
// known before it is instantiated. Comparing or hashing it can panic with a
// new error value.
func dynamic(t types.Type) bool {
	switch u := under(t).(type) {
	case nil, *types.Interface:
		return true
	case *types.Array:
		return dynamic(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if dynamic(f.Type()) {
				return true
			}
		}
	}
	return false
}

// compared reads one side of a comparison.
func (u *unit) compared(e ast.Expr) {
	if e != nil && !u.info.Types[e].IsNil() && dynamic(u.info.TypeOf(e)) {
		u.doubt("a comparison of interfaces")
	}
}

// operator reads the operation of x op y.
func (u *unit) operator(op token.Token, x, y ast.Expr) {
	t := u.info.TypeOf(x)
	switch op {
	case token.ADD, token.ADD_ASSIGN:
		if b, ok := under(t).(*types.Basic); !ok || b.Info()&types.IsString != 0 {
			u.doubt("a string concatenation")
		}
	case token.EQL, token.NEQ:
		if !u.info.Types[x].IsNil() && !u.info.Types[y].IsNil() {
			u.compared(x)
			u.compared(y)
		}
	case token.QUO, token.REM, token.SHL, token.SHR, token.QUO_ASSIGN, token.REM_ASSIGN, token.SHL_ASSIGN, token.SHR_ASSIGN:
		// These panic with a value that exists already.
		u.facts.mayPanic = true
	}
}

// whole reads the use of all of variable x. The compiler builds a slice that
// is only appended to on the stack, and copies it to the heap where it leaves
// its variable: an assignment, a return, a range or an argument of an inlined
// call (cmd/compile/internal/slice). No message says so.
func (u *unit) whole(x types.Object) {
	if x, ok := x.(*types.Var); ok && u.s.grown[x] {
		u.doubt("a slice built by append, which moves to the heap where it is used")
	}
}

// operand reads an expression of which only a part or the length is used.
func (u *unit) operand(e ast.Expr) {
	t := u.info.TypeOf(e) // nil for the blank identifier
	if _, ok := ast.Unparen(e).(*ast.Ident); !ok || t != nil && tooLarge(t) {
		u.expr(e)
	}
}

// expr reads an expression that is evaluated.
func (u *unit) expr(e ast.Expr) {
	if e == nil {
		return
	}
	tv, known := u.info.Types[e]
	if known && (tv.IsType() || tv.Value != nil || tv.IsNil()) {
		return
	}
	if known && tv.Type != nil && !tv.IsBuiltin() && tooLarge(tv.Type) {
		u.facts.doubts = append(u.facts.doubts, doubt{"a value too large for the stack, or of unknown size", !parametric(tv.Type)})
	}
	switch e := e.(type) {
	case *ast.BasicLit:
	case *ast.Ident:
		u.whole(u.info.ObjectOf(e))
	case *ast.ParenExpr:
		u.expr(e.X)
	case *ast.FuncLit:
		u.doubt("a function literal")
		u.lits = append(u.lits, e)
	case *ast.CompositeLit:
		u.literal(e, tv.Type)
	case *ast.SelectorExpr:
		sel := u.info.Selections[e]
		if sel == nil {
			return // a name in another package
		}
		if sel.Kind() != types.FieldVal {
			u.doubt("a method value")
		}
		u.field(sel)
		u.expr(e.X)
	case *ast.StarExpr:
		u.facts.mayPanic = true
		u.expr(e.X)
	case *ast.UnaryExpr:
		if lit, ok := ast.Unparen(e.X).(*ast.CompositeLit); ok && e.Op == token.AND {
			u.operation(lit.Lbrace, e.OpPos, "&")
			u.literal(lit, u.info.TypeOf(lit))
			return
		}
		if e.Op == token.ARROW {
			u.doubt("a channel operation")
		}
		u.expr(e.X)
	case *ast.BinaryExpr:
		u.expr(e.X)
		u.expr(e.Y)
		u.operator(e.Op, e.X, e.Y)
	case *ast.IndexExpr:
		u.index(e)
	case *ast.SliceExpr:
		u.operand(e.X)
		for _, b := range []ast.Expr{e.Low, e.High, e.Max} {
			if b != nil {
				u.expr(b)
				if v := u.info.Types[b].Value; v == nil || v.ExactString() != "0" {
					u.doubt("a slice expression that can panic")
				}
			}
		}
		u.facts.mayPanic = true
	case *ast.CallExpr:
		u.call(e)
	default: // a type assertion, an instantiation, or something new
		u.doubt("an operation that is not known to be harmless")
	}
}

// field reads the implicit steps of x.f.
func (u *unit) field(sel *types.Selection) {
	if sel.Indirect() || isPointer(sel.Recv()) {
		u.facts.mayPanic = true
	}
}

func (u *unit) index(e *ast.IndexExpr) {
	u.operand(e.X)
	u.expr(e.Index)
	t := under(u.info.TypeOf(e.X))
	if p, ok := t.(*types.Pointer); ok {
		u.facts.mayPanic = true
		t = under(p.Elem())
	}
	switch t := t.(type) {
	case *types.Array:
		if u.info.Types[e.Index].Value == nil {
			u.doubt("an index that can panic")
		}
	case *types.Map:
		u.converted(e.Index, t.Key())
		if dynamic(t.Key()) {
			u.doubt("a map key that can panic")
		}
	default:
		u.doubt("an index that can panic")
	}
}

// literal reads the elements of a composite literal of type t.
func (u *unit) literal(e *ast.CompositeLit, t types.Type) {
	if p, ok := under(t).(*types.Pointer); ok { // the & is elided
		u.operation(e.Lbrace, e.Lbrace, "&")
		t = p.Elem()
	}
	element := func(e ast.Expr, t types.Type) {
		u.expr(e)
		u.converted(e, t)
	}
	switch t := under(t).(type) {
	case *types.Struct:
		for i, x := range e.Elts {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				element(kv.Value, u.info.TypeOf(kv.Key))
			} else {
				element(x, t.Field(i).Type())
			}
		}
	case *types.Array, *types.Slice:
		elem := t.(interface{ Elem() types.Type }).Elem()
		if _, ok := t.(*types.Slice); ok {
			u.operation(e.Lbrace, e.Lbrace, "")
		}
		for _, x := range e.Elts {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				x = kv.Value
			}
			element(x, elem)
		}
	default:
		u.doubt("a map literal")
		for _, x := range e.Elts {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				u.expr(kv.Key)
				x = kv.Value
			}
			u.expr(x)
		}
	}
}

func (u *unit) call(e *ast.CallExpr) {
	fun := ast.Unparen(e.Fun)
	tv := u.info.Types[fun]
	if tv.IsType() {
		u.expr(e.Args[0])
		u.conversion(u.info.TypeOf(e.Args[0]), tv.Type)
		return
	}
	if tv.IsBuiltin() {
		u.builtin(e, fun)
		return
	}
	sig, _ := under(tv.Type).(*types.Signature)
	fn := typeutil.StaticCallee(u.info, e)
	if fn == nil || sig == nil {
		u.expr(fun)
		for _, a := range e.Args {
			u.expr(a)
		}
		u.doubt("a call whose target is not known")
		return
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if s := u.info.Selections[sel]; s != nil {
			u.field(s)
			u.expr(sel.X)
		}
	}
	if d := u.v.callee(fn); d != nil {
		u.facts.doubts = append(u.facts.doubts, *d)
	}
	u.pass(e.Args, sig.Params(), sig.Variadic() && !e.Ellipsis.IsValid())
}

// conversion reads an explicit conversion. Numbers, and values whose type has
// the same underlying type, keep their storage.
func (u *unit) conversion(from, to types.Type) {
	b, basic := under(to).(*types.Basic)
	a, fromBasic := under(from).(*types.Basic)
	switch {
	case isTypeParam(to) || from == nil || isTypeParam(from) || types.IsInterface(to):
		u.boxes(to)
		u.doubt("a conversion")
	case types.Identical(under(from), under(to)):
	case basic && b.Info()&types.IsString == 0 && (fromBasic && a.Info()&types.IsString == 0 || b.Kind() == types.UnsafePointer):
	case basic && fromBasic && b.Info()&types.IsString != 0 && a.Info()&types.IsString != 0:
	default:
		u.doubt("a conversion")
	}
}

func (u *unit) builtin(e *ast.CallExpr, fun ast.Expr) {
	name := ""
	if id, ok := fun.(*ast.Ident); ok {
		name = id.Name
	}
	for _, a := range e.Args {
		if name == "len" || name == "cap" {
			u.operand(a)
		} else {
			u.expr(a)
		}
	}
	switch name {
	case "len", "cap", "real", "imag", "complex", "copy", "min", "max", "print", "println":
	case "new":
		if !u.info.Types[e.Args[0]].IsType() {
			u.doubt("new of a value")
		}
		u.operation(e.Lparen, e.Lparen, "new(")
	case "make":
		u.operation(e.Lparen, e.Lparen, "make(")
		t := u.info.TypeOf(e)
		if isTypeParam(t) {
			u.doubt("a make of a type parameter")
		}
		for _, a := range e.Args[1:] {
			if u.info.Types[a].Value == nil && !u.fits(a, t) {
				u.facts.mayPanic = true
			}
		}
	default:
		u.doubt("a call of a builtin that may allocate")
	}
}

// fits reports that a make of type t with the length n cannot be too large: n
// is the length of something whose elements are at least as large.
func (u *unit) fits(n ast.Expr, t types.Type) bool {
	c, ok := ast.Unparen(n).(*ast.CallExpr)
	if !ok || len(c.Args) != 1 || !u.info.Types[ast.Unparen(c.Fun)].IsBuiltin() {
		return false
	}
	if id, ok := ast.Unparen(c.Fun).(*ast.Ident); !ok || id.Name != "len" && id.Name != "cap" {
		return false
	}
	made, ok := under(t).(*types.Slice)
	if !ok || parametric(made.Elem()) {
		return false
	}
	size := gcSizes.Sizeof(made.Elem())
	switch x := under(u.info.TypeOf(c.Args[0])).(type) {
	case *types.Basic:
		return size <= 1
	case *types.Slice:
		return !parametric(x.Elem()) && size <= gcSizes.Sizeof(x.Elem())
	}
	return false
}

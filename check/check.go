// Package check turns syntax trees into the typed, monomorphic, desugared HIR.
//
// Generic code is checked once per instantiation, with concrete types bound to
// the type parameters, so there are no type variables anywhere: inference
// matches the written parameter types (ast) against concrete argument types.
package check

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// Input holds the parsed files of every package. Std is keyed by import path
// ("strings"), User by import path as written or relative to the main package
// ("./geometry", "geometry"); "" is the main package.
type Input struct {
	Prelude []*ast.File
	Std     map[string][]*ast.File
	// StdNames names every std package, parsed or not. Only the
	// packages a program imports are parsed into Std, so a hint
	// that a name is a std package must look here, not in Std.
	StdNames map[string]bool
	User     map[string][]*ast.File
	Info     *Info // filled in when not nil, for editor tools
	// Imports and Prefixes are set for a program with an alloy.mod: what each
	// import of a package of the program's or of a module means, and what the
	// symbols of each package of User start with.
	Imports  map[Import]Imported
	Prefixes map[string]string
	// Dependencies are the keys of User that are of other modules.
	Dependencies map[string]bool
	// Modules names the module of each of Dependencies, and Allow what each
	// module may use of the system: names of service.All.
	Modules map[string]string
	Allow   map[string][]string
	// AllowC has the modules that may call C, which no service implies. Link is
	// the C libraries that each module names; the main module's key is "".
	AllowC map[string]bool
	Link   map[string][]string
	// C is filled in when not nil, with the modules that call C. Nothing is
	// reported then for those that AllowC lacks.
	C *[]CUse
	// Uses is filled in when not nil, with what every dependency uses. Nothing
	// is reported then for what Allow lacks.
	Uses *[]Use
	// FuncUses is filled in when not nil, with what each declared function
	// was found to reach of the system, by where it is declared.
	FuncUses *map[ast.Pos]FuncUse
	// Keep asks for more functions than main needs. alloyc check reports the
	// errors of moves and borrows only in what is kept.
	Keep Keep
}

// Keep says which functions the program has besides those that main needs.
type Keep int

const (
	KeepNeeded  Keep = iota // none
	KeepPackage             // those of the main package
	KeepProgram             // those of all of User but Dependencies
)

// Import is an import of the path Path in the package with the key From.
type Import struct{ From, Path string }

// Imported is the key in User of the package imported, or why there is none.
type Imported struct{ Key, Err, Help string }

type pkgKind int

const (
	pkgUser pkgKind = iota
	pkgStd
	pkgPrelude
)

type pkg struct {
	path, name string
	prefix     string // of symbols and type names: "main.", "" for the prelude
	kind       pkgKind
	objs       map[string]any // *funcObj, *typeObj, *constObj
	funcs      []*funcObj     // in source order, methods included
	files      []*file
}

func (p *pkg) std() bool { return p.kind != pkgUser }

type file struct {
	pkg     *pkg
	ast     *ast.File
	imports map[string]*importRef

	// Written by the checker for a type of the program: may use all its parts.
	generated bool
}

type importRef struct {
	pkg  *pkg
	decl *ast.Import
	used bool
}

type typeObj struct {
	pkg   *pkg
	file  *file
	d     *ast.TypeDecl
	order int
	busy  bool // an alias being followed
	// Of a type declared in a function: its unique name, and what the function
	// makes visible to it.
	sym   string
	env   map[string]*types.Type
	local *localType
}

type constObj struct {
	pkg   *pkg
	file  *file
	d     *ast.ConstDecl
	state int // 0 new, 1 being evaluated, 2 done
	val   *opd
}

type tparam struct {
	name string
	con  ast.TypeExpr
}

type funcObj struct {
	pkg     *pkg
	file    *file
	d       *ast.FuncDecl
	tparams []tparam // receiver parameters first, implicit interface parameters last
	recv    ast.TypeExpr
	params  []ast.Param // interface types replaced by implicit type parameters
	insts   map[string]*inst
	bad     bool
}

// inst is one instantiation of a function.
type inst struct {
	obj    *funcObj
	env    map[string]*types.Type
	hf     *hir.Func
	params []*types.Type // lowered, receiver first
	result *types.Type
	note   string // "Max[User]" when the function is generic
	from   *instFrom
	deps   []*hir.Func
}

type methodKey struct {
	t    *types.Type
	name string
}

type methodHit struct {
	obj  *funcObj
	env  map[string]*types.Type
	fail string // why the only candidate doesn't apply
}

type checker struct {
	ix *Info // nil when compiling
	// arms says, for each arm of a match on a type, whether any instance has
	// checked it. Only kept for ix.
	arms     map[ast.Pos]bool
	deferred int // hidden locals made for deferred arguments
	U        *types.Universe
	d        *diag.List
	in       *Input
	prelude  *pkg
	pkgs     map[string]*pkg
	pkgList  []*pkg
	methods  map[string][]*funcObj
	hits     map[methodKey]*methodHit

	fnDiags []int // indexes of the errors found inside function bodies

	bad *types.Type // the type of anything that already had an error

	tBool, tInt, tUint, tByte, tRune, tF64, tString, tVoid, tNever, tI32 *types.Type

	work    []*inst
	externs map[string]*inst
	clashes map[ast.Pos]*inst // externs declared again with another signature
	funcs   []*hir.Func
	deps    map[*hir.Func][]*hir.Func
	owners  map[*hir.Func]owner // of functions with a source
	boxed   map[*hir.Func][]boxing
	// boxDeps are the vtable methods a function depended on only because it
	// boxed a value, recorded apart from its calls: funcUses must not credit
	// them unless the function also dispatches through that interface.
	boxDeps map[*hir.Func]map[*hir.Func]bool
	// indirectParam are the functions that call through a function value
	// that is exactly one of their parameters, by parameter index: the
	// unknown is explained by that parameter, so a caller that supplied a
	// literal closure for it (whose body is walked through the dep edge)
	// does not inherit it. indirectRest are the functions opaque for any
	// other reason, calling a func value from a field or a local among them,
	// whose unknown always propagates.
	indirectParam map[*hir.Func]map[int]bool
	indirectRest  map[*hir.Func]bool
	// callArgs records, per (caller, callee) pair and callee parameter
	// index, what callers supplied for that parameter across all recorded
	// direct calls: whether always a literal closure, and otherwise which
	// caller parameters (or something else) supplied it. funcUses uses it
	// to decide whether a callee's parameter-explained unknown reaches a
	// caller at all, and as what.
	callArgs map[callEdge]*callArgsRec
	pend     []pendCall
	// liveCache memoizes paramCallKind for one funcUses run.
	liveCache map[liveParamKey]int
	// ifaceStubs is, for a dispatch stub, the interface it dispatches for,
	// and ifaceStubIdx its method's index in that interface's method list,
	// which is the order vtable entries are built in.
	ifaceStubs   map[*hir.Func]*types.Type
	ifaceStubIdx map[*hir.Func]int
	insts        int
	// bound are the methods that constrain the type parameters of an instance.
	bound map[*hir.Func]map[string]bool
	// boundArgs are the type arguments for the constrained parameters.
	boundArgs map[*hir.Func][]*types.Type

	under      map[*types.Type]*types.Type // distinct type -> what it's made of
	incomplete map[*types.Type]bool
	fresh      []*types.Type // instantiated since the outermost instantiation began
	depth      int
	settled    []func() // to do once the types being made are complete
	copyMemo   map[*types.Type]bool
	anon       map[*ast.StructType]string

	gen map[string]*hir.Func // clone$T, eq$T, ...

	localTypes  map[localKey]*typeObj
	convs       []*ifaceConv
	promos      map[promoKey]*promotion
	jsonInsts   map[jsonKey]*inst           // the functions written for std/json
	fieldsTypes map[*types.Type]*types.Type // synthetic fields loop variable types
	from        *instFrom                   // of the instance being checked
	loopBinds   map[ast.Pos]*ast.BindPat    // see operandBind

	ifaces    map[*types.Type]*ifaceInfo
	vtables   []*hir.VTable
	tables    []*hir.Table
	vtableIdx map[vtableKey]int

	// Which func parameters end up being called from several tasks.
	shareEdges map[paramRef][]paramRef
	shared     map[paramRef]bool
	mutSites   []mutSite
	ownMut     map[*types.Type]bool // func types of own funcs that change their captures
	selectRT   *hir.Func
	selectCase *types.Type
}

type paramRef struct {
	fn *hir.Func
	i  int
}

// callEdge identifies one caller-to-callee pair of instantiated functions.
type callEdge struct {
	from, to *hir.Func
}

// liveParamKey identifies one parameter of one instantiated function for
// paramInvokedLive's memo.
type liveParamKey struct {
	hf *hir.Func
	i  int
}

// callArgsRec is what recorded calls from one caller to one callee supplied
// for each callee parameter index: allLit when every recorded call supplied
// a literal closure, paramSrc the caller parameters some call supplied
// instead, and otherSrc when some call supplied anything else. litFns are
// the literal functions supplied for an index, when the supplied values
// unwrapped to ones directly: funcUses walks chains through them, and a
// caller may supply different literals at different calls.
type callArgsRec struct {
	seen     map[int]bool
	allLit   map[int]bool
	paramSrc map[int]map[int]bool
	otherSrc map[int]bool
	litFns   map[int]map[*hir.Func]bool
}

// pendCall is an indirect call through a local func value whose target is
// only known once the caller's body is complete (the local's initializer).
// funcUses resolves it, then records it like a direct call.
type pendCall struct {
	from         *hir.Func
	local        *hir.Local
	lit          []bool
	litFn        []*hir.Func
	param        []int // caller parameter index per argument, or -1
	anyParamCall bool  // some argument is a caller parameter of may-call type
}

// mutSite is a func value passed to a parameter: a closure that changes what it
// captured, or (typ set) one of unknown origin.
type mutSite struct {
	to  paramRef
	pos ast.Pos
	typ *types.Type
}

func newChecker(in *Input, d *diag.List) *checker {
	c := &checker{jsonInsts: map[jsonKey]*inst{}, U: types.NewUniverse(), d: d, in: in, pkgs: map[string]*pkg{}, methods: map[string][]*funcObj{},
		hits: map[methodKey]*methodHit{}, externs: map[string]*inst{}, clashes: map[ast.Pos]*inst{}, deps: map[*hir.Func][]*hir.Func{}, owners: map[*hir.Func]owner{}, boxed: map[*hir.Func][]boxing{}, boxDeps: map[*hir.Func]map[*hir.Func]bool{},
		indirectParam: map[*hir.Func]map[int]bool{}, indirectRest: map[*hir.Func]bool{}, callArgs: map[callEdge]*callArgsRec{}, ifaceStubs: map[*hir.Func]*types.Type{}, ifaceStubIdx: map[*hir.Func]int{}, bound: map[*hir.Func]map[string]bool{}, boundArgs: map[*hir.Func][]*types.Type{},
		under: map[*types.Type]*types.Type{}, incomplete: map[*types.Type]bool{}, copyMemo: map[*types.Type]bool{},
		anon: map[*ast.StructType]string{}, ifaces: map[*types.Type]*ifaceInfo{}, vtableIdx: map[vtableKey]int{}, gen: map[string]*hir.Func{}, shareEdges: map[paramRef][]paramRef{}, shared: map[paramRef]bool{}, ownMut: map[*types.Type]bool{}, localTypes: map[localKey]*typeObj{}, promos: map[promoKey]*promotion{}}
	if c.ix = in.Info; c.ix != nil {
		c.ix.Dots = map[ast.Pos]*types.Type{}
	}
	c.bad, _ = c.U.NamedType(types.Struct, "<error>")
	b := c.U.Basic
	c.tBool, c.tInt, c.tUint, c.tByte, c.tRune = b(types.Bool), b(types.Int64), b(types.Uint64), b(types.Uint8), b(types.Int32)
	c.tF64, c.tString, c.tVoid, c.tNever, c.tI32 = b(types.Float64), b(types.String), b(types.Void), b(types.Never), b(types.Int32)
	return c
}

// Check type-checks the program. It returns nil if there were errors.
func Check(in *Input, d *diag.List) *hir.Program {
	c := newChecker(in, d)
	before := len(d.Diags)
	c.prelude = c.collect("", "prelude", pkgPrelude, in.Prelude)
	main := c.collect("", "main", pkgUser, in.User[""])
	for i := 0; i < len(c.pkgList); i++ { // grows as imports are found
		c.link(c.pkgList[i])
	}
	noC := c.checkC()
	for _, p := range c.pkgList {
		for _, fo := range p.funcs {
			c.prepare(fo)
			if fo.d.Extern && !p.std() && (fo.d.Recv != nil || len(fo.tparams) > 0) {
				c.errf(fo.d.Pos, "extern func %s: a C function can't be a method or have type parameters", fo.d.Name).Help = "that includes parameters that are interfaces"
				fo.bad = true
			}
		}
	}
	var entry *inst
	for _, p := range c.pkgList {
		if p.kind == pkgUser {
			c.checkPackage(p)
		}
	}
	if fo, ok := main.objs["main"].(*funcObj); ok {
		if len(fo.tparams)+len(fo.d.Params) > 0 {
			c.errf(fo.d.Pos, "func main must have no parameters and no type parameters")
		} else {
			entry = c.instantiate(fo, nil, fo.d.Pos)
		}
	} else {
		pos := ast.Pos{File: "main.alloy", Line: 1, Col: 1}
		if len(main.files) > 0 {
			pos.File = main.files[0].ast.Path
		}
		before++ // an editor shows a library without this error
		c.errf(pos, "function main is not declared in the main package")
	}
	c.drain()
	var start *hir.Func
	if entry != nil && !entry.obj.bad {
		start = c.entryPoint(entry)
		c.drain()
	}
	c.externClashes()
	c.finishConvs()
	c.finishInfo()
	c.checkSharedClosures()
	for _, p := range c.pkgList {
		if p.kind == pkgUser {
			c.unusedImports(p)
		}
	}
	broken := len(d.Diags) > before
	if in.FuncUses != nil {
		*in.FuncUses = c.funcUses(broken)
	}
	if in.Info != nil {
		// The unused methods are cut out of the vtables below.
		var tables []*hir.VTable
		for _, v := range c.vtables {
			t := *v
			tables = append(tables, &t)
		}
		in.Info.FuncUses = sync.OnceValue(func() map[ast.Pos]FuncUse {
			c.vtables = tables
			return c.funcUses(broken)
		})
	}
	if in.Uses != nil {
		*in.Uses = c.uses()
	} else if len(d.Diags) == before+noC {
		c.checkServices()
	}
	if len(d.Diags) > before || start == nil {
		return nil
	}
	funcs := c.reachable(start)
	used := map[*hir.Func]bool{}
	for _, h := range funcs {
		used[h] = true
	}
	for _, v := range c.vtables { // only unused functions mention the others
		for _, m := range v.Methods {
			if !used[m] {
				v.Methods = nil
				break
			}
		}
	}
	prog := &hir.Program{U: c.U, Main: start, Funcs: funcs, VTables: c.vtables, Tables: c.tables}
	c.erase(prog)
	return prog
}

func (c *checker) errf(pos ast.Pos, format string, args ...any) *diag.Diag {
	return c.d.Errorf(pos, format, args...)
}

// dropFnDiags forgets the errors found in function bodies since there were n.
// Errors about declarations and types stay: they are reported only once.
func (c *checker) dropFnDiags(n int) {
	drop := map[int]bool{}
	for len(c.fnDiags) > 0 && c.fnDiags[len(c.fnDiags)-1] >= n {
		drop[c.fnDiags[len(c.fnDiags)-1]] = true
		c.fnDiags = c.fnDiags[:len(c.fnDiags)-1]
	}
	kept := c.d.Diags[:n]
	for i := n; i < len(c.d.Diags); i++ {
		if !drop[i] {
			kept = append(kept, c.d.Diags[i])
		}
	}
	c.d.Diags = kept
}

// ---- packages ----

func (c *checker) collect(key, name string, kind pkgKind, files []*ast.File) *pkg {
	p := &pkg{path: key, name: name, kind: kind, objs: map[string]any{}}
	switch kind {
	case pkgPrelude:
	case pkgStd:
		p.prefix = strings.ReplaceAll(key, "/", ".") + "."
	default:
		if p.prefix = c.in.Prefixes[key]; p.prefix != "" {
			break
		}
		p.prefix = name + "."
		for _, q := range c.pkgList {
			if q.prefix == p.prefix {
				p.prefix = strings.ReplaceAll(strings.Trim(key, "./"), "/", ".") + "."
			}
		}
	}
	c.pkgList = append(c.pkgList, p)
	order := 0
	add := func(name string, pos ast.Pos, o any) {
		if name == "_" {
			return
		}
		if _, dup := p.objs[name]; dup {
			c.errf(pos, "%s is declared twice in this package", name)
			return
		}
		p.objs[name] = o
	}
	for _, af := range files {
		if af == nil {
			continue
		}
		f := &file{pkg: p, ast: af, imports: map[string]*importRef{}}
		p.files = append(p.files, f)
		for _, d := range af.Decls {
			order++
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Name == "init" && d.Recv == nil && kind == pkgUser {
					c.errf(d.Pos, "there are no init functions; call what is needed from main")
				}
				fo := &funcObj{pkg: p, file: f, d: d, insts: map[string]*inst{}}
				p.funcs = append(p.funcs, fo)
				if d.Recv == nil {
					add(d.Name, d.Pos, fo)
				} else {
					for _, o := range c.methods[d.Name] {
						if o.pkg == p && typeString(o.d.Recv.Type) == typeString(d.Recv.Type) {
							c.errf(d.Pos, "method %s of %s is declared twice", d.Name, typeString(d.Recv.Type))
							fo.bad = true
						}
					}
					if !fo.bad {
						c.methods[d.Name] = append(c.methods[d.Name], fo)
					}
				}
			case *ast.TypeDecl:
				add(d.Name, d.Pos, &typeObj{pkg: p, file: f, d: d, order: order})
			case *ast.ConstDecl:
				add(d.Name, d.Pos, &constObj{pkg: p, file: f, d: d})
			}
		}
	}
	return p
}

// link resolves the imports of a package, collecting packages on first use.
func (c *checker) link(p *pkg) {
	for _, f := range p.files {
		for _, im := range f.ast.Imports {
			q := c.findPackage(p, im.Path)
			if q == nil {
				if r := c.in.Imports[Import{p.path, im.Path}]; r.Err != "" {
					c.errf(im.Pos, "%s", r.Err).Help = r.Help
				} else if h := c.errf(im.Pos, "package %q not found", im.Path); moduleImport(im.Path) {
					h.Help = "packages of other repositories need an alloy.mod: run alloyc mod init PATH, then alloyc get " + im.Path
				} else if !strings.HasPrefix(im.Path, ".") {
					h.Help = "std packages are fmt ffi strings strconv os bufio math time sort errors sync args path rand testing unicode json log regexp os/exec os/signal crypto/hmac crypto/sha256 crypto/sha512 crypto/sha1 crypto/md5 crypto/aead compress/flate compress/gzip compress/zlib hash/crc32 encoding/hex encoding/base64 encoding/csv bytes slices maps container/heap container/deque container/set container/list text/tabwriter; a package of yours is imported by a path starting with ./"
				}
				q = &pkg{path: im.Path, name: path.Base(im.Path), objs: nil}
			}
			name := im.Name
			if name == "" {
				name = q.name
			}
			if _, dup := f.imports[name]; dup {
				c.errf(im.Pos, "%s is imported twice in this file", name)
				continue
			}
			f.imports[name] = &importRef{pkg: q, decl: im}
		}
	}
}

// moduleImport reports whether a path is of a package of a module: its first
// part has a dot, which no std path has.
func moduleImport(imp string) bool {
	first, _, _ := strings.Cut(imp, "/")
	return !strings.HasPrefix(imp, ".") && strings.Contains(first, ".")
}

func (c *checker) findPackage(from *pkg, imp string) *pkg {
	if r, ok := c.in.Imports[Import{from.path, imp}]; ok {
		if r.Err != "" {
			return nil
		}
		return c.userPackage(r.Key, path.Base(r.Key))
	}
	key := "std/" + imp
	if !strings.HasPrefix(imp, ".") {
		if p := c.pkgs[key]; p != nil {
			return p
		}
		files, ok := c.in.Std[imp]
		if ok || imp == "fmt" {
			p := c.collect(imp, path.Base(imp), pkgStd, files)
			c.pkgs[key] = p
			return p
		}
	}
	if c.in.Imports != nil {
		return nil // every other package is in Imports
	}
	joined := path.Join(from.path, imp)
	for _, try := range []string{imp, joined, "./" + joined, path.Clean(imp)} {
		files, ok := c.in.User[try]
		if !ok || try == "" {
			continue
		}
		if len(files) > 0 {
			return c.userPackage(try, path.Base(joined))
		}
	}
	return nil
}

// userPackage collects the package User[key] on its first use. name is what it
// is called if its files don't say.
func (c *checker) userPackage(key, name string) *pkg {
	clean := path.Clean(key)
	if p := c.pkgs["user/"+clean]; p != nil {
		return p
	}
	files := c.in.User[key]
	if len(files) > 0 && files[0] != nil && files[0].Package != "" {
		name = files[0].Package
	}
	p := c.collect(clean, name, pkgUser, files)
	c.pkgs["user/"+clean] = p
	return p
}

func (c *checker) unusedImports(p *pkg) {
	for _, f := range p.files {
		for _, im := range f.ast.Imports {
			for name, r := range f.imports {
				if r.decl == im && !r.used {
					c.errf(im.Pos, "%q is imported and not used", im.Path)
					_ = name
				}
			}
		}
	}
}

// prepare works out the type parameters of a function: those written, those a
// receiver binds (func (s Stack[T]) ..), and one per interface parameter.
func (c *checker) prepare(fo *funcObj) {
	s := &tscope{pkg: fo.pkg, file: fo.file}
	declared := map[string]bool{}
	var own []tparam
	for _, tp := range fo.d.TypeParams {
		if declared[tp.Name] {
			c.errf(tp.Pos, "type parameter %s is declared twice", tp.Name)
			continue
		}
		declared[tp.Name] = true
		own = append(own, tparam{tp.Name, tp.Constraint})
	}
	if r := fo.d.Recv; r != nil {
		if nt, ok := r.Type.(*ast.NamedType); ok {
			if to, ok := c.lookupType(s, nt, false).(*typeObj); ok {
				if _, iface := to.d.Type.(*ast.InterfaceType); iface {
					c.errf(r.Pos, "%s is an interface, which can't have methods of its own", nt.Name).Help = "write a function that takes it as a parameter"
					fo.bad = true
					delete(c.methods, fo.d.Name)
				}
			}
		}
		fo.recv = r.Type
		if nt, ok := r.Type.(*ast.NamedType); ok {
			to, _ := c.lookupType(s, nt, false).(*typeObj)
			for i, a := range nt.Args {
				an, ok := a.(*ast.NamedType)
				if !ok || an.Pkg != "" || len(an.Args) > 0 || declared[an.Name] || c.isTypeName(s, an.Name) {
					continue
				}
				declared[an.Name] = true
				tp := tparam{name: an.Name}
				if to != nil && i < len(to.d.TypeParams) {
					tp.con = c.recvConstraint(to, nt, i)
				}
				fo.tparams = append(fo.tparams, tp)
			}
		}
	}
	fo.tparams = append(fo.tparams, own...)
	fo.params = append([]ast.Param(nil), fo.d.Params...)
	for i := range fo.params {
		nt, ok := fo.params[i].Type.(*ast.NamedType)
		if !ok || declared[nt.Name] || !c.isInterface(s, nt) {
			continue
		}
		name := fmt.Sprintf("$%d", i)
		fo.tparams = append(fo.tparams, tparam{name, nt})
		fo.params[i].Type = &ast.NamedType{Pos: nt.Pos, Name: name}
	}
	for i, p := range fo.params {
		for _, q := range fo.params[:i] {
			if p.Name != "" && p.Name != "_" && p.Name == q.Name {
				c.errf(p.Pos, "parameter %s is declared twice", p.Name)
			}
		}
	}
}

// recvConstraint is the constraint of the i-th type parameter of a type, if it
// can be used unchanged in the package of a method.
func (c *checker) recvConstraint(to *typeObj, nt *ast.NamedType, i int) ast.TypeExpr {
	if con, ok := to.d.TypeParams[i].Constraint.(*ast.NamedType); ok && len(con.Args) == 0 {
		return con
	}
	return nil
}

func (c *checker) checkPackage(p *pkg) {
	type item struct {
		order int
		name  string
	}
	var names []item
	for n, o := range p.objs {
		switch o := o.(type) {
		case *typeObj:
			names = append(names, item{o.order, n})
		case *constObj:
			names = append(names, item{1 << 30, n})
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if names[i].order != names[j].order {
			return names[i].order < names[j].order
		}
		return names[i].name < names[j].name
	})
	for _, it := range names {
		switch o := p.objs[it.name].(type) {
		case *typeObj:
			if len(o.d.TypeParams) == 0 {
				if _, isIface := o.d.Type.(*ast.InterfaceType); isIface {
					c.ifaceMethods(o, o.scope(nil))
					continue
				}
				c.typeInst(o, nil, o.d.Pos)
			}
		case *constObj:
			c.constValue(o, o.d.Pos)
		}
	}
	for _, fo := range p.funcs {
		if len(fo.tparams) == 0 && !fo.bad {
			c.instantiate(fo, nil, fo.d.Pos)
		}
	}
}

func (c *checker) drain() {
	for len(c.work) > 0 {
		in := c.work[0]
		c.work = c.work[1:]
		c.checkBody(in)
	}
}

// entryPoint wraps a main that returns a Result: exit code 1 on Err.
func (c *checker) entryPoint(m *inst) *hir.Func {
	pos := m.hf.Pos
	if m.result.Kind == types.Void {
		return m.hf
	}
	if !c.isPrelude(m.result, "Result") || m.result.Named.Args[0].Kind != types.Void {
		c.errf(pos, "func main can return nothing or Result[void], not %s", c.ts(m.result))
		return nil
	}
	hf := &hir.Func{Sym: "main$exit", Pos: pos, Result: c.tI32}
	f := c.synth(hf, pos)
	code := func(n int64) hir.Expr { return &hir.Const{T: hir.T{Ty: c.tI32, Pos: pos}, V: n} }
	e := &hir.Local{Name: "err", Type: m.result.Named.Variants[1].Types[0], Pos: pos}
	ev := f.synthVar(e)
	bad := f.blockExpr(pos, func() *opd {
		sink := f.fmtSink(pos)
		f.fmtRaw(sink, "error: ", pos)
		f.fmtValue(sink, ev, plainSpec(), pos)
		f.fmtRaw(sink, "\n", pos)
		f.emitCall(pos, f.preludeCall(pos, "__fmt_stderr", f.moveOf(sink)))
		return &opd{x: code(1), t: c.tI32, pos: pos}
	})
	f.finish(&hir.Match{T: hir.T{Ty: c.tI32, Pos: pos}, X: f.callHIR(pos, m.hf), ByMove: true, Exhaustive: true, Arms: []*hir.Arm{
		{Pat: &hir.VariantPat{Type: m.result, Variant: 0}, Body: code(0)},
		{Pat: &hir.VariantPat{Type: m.result, Variant: 1, Args: []hir.Pat{&hir.BindPat{Local: e, Mode: hir.BindMove}}}, Body: bad.x, Cold: true},
	}})
	return hf
}

// reachable lists the functions main needs, callers before callees, plus every
// drop method of a type that exists and what Input.Keep asks for.
func (c *checker) reachable(main *hir.Func) []*hir.Func {
	seen := map[*hir.Func]bool{}
	var out []*hir.Func
	var visit func(f *hir.Func)
	visit = func(f *hir.Func) {
		if seen[f] {
			return
		}
		seen[f] = true
		out = append(out, f)
		for _, g := range c.deps[f] {
			visit(g)
		}
	}
	visit(main)
	for _, f := range c.funcs {
		p := c.owners[f].pkg
		keep := false
		if p != nil && p.kind == pkgUser {
			keep = c.in.Keep == KeepPackage && p.path == "" || c.in.Keep == KeepProgram && !c.in.Dependencies[p.path]
		}
		if c.deps[f] != nil && (keep || strings.HasSuffix(f.Sym, ".drop")) {
			visit(f)
		}
	}
	return out
}

// checkSharedClosures reports closures that change a captured variable and are
// handed to a function that calls them from several tasks.
func (c *checker) checkSharedClosures() {
	var reaches func(p paramRef, seen map[paramRef]bool) bool
	reaches = func(p paramRef, seen map[paramRef]bool) bool {
		if c.shared[p] {
			return true
		}
		if seen[p] {
			return false
		}
		seen[p] = true
		for _, q := range c.shareEdges[p] {
			if reaches(q, seen) {
				return true
			}
		}
		return false
	}
	for _, s := range c.mutSites {
		if (s.typ == nil || c.ownMut[s.typ]) && reaches(s.to, map[paramRef]bool{}) {
			c.errf(s.pos, "this function %s a variable it captured, but %s calls it from several tasks at once", map[bool]string{true: "changes", false: "may change"}[s.typ == nil], prettySym(s.to.fn.Sym)).Help =
				"return the values and combine them afterwards, or use an Atomic or a Mutex"
		}
	}
}

func prettySym(s string) string { return strings.ReplaceAll(s, "main.", "") }

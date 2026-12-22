package loopown

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/typedreset"
)

// TestFilesChangeCallee: in a test build, code that the decision rests on calls
// another function than the one that was analysed, because an in-package test
// file declares it.
const TestFilesChangeCallee = "test_files_change_callee"

// emitted is the predeclared names that the loop rewrites may add to a file.
var emitted = []string{"byte", "cap", "clear", "int", "len", "make", "nil"}

// testBuild answers what in-package test files change for code outside them. go
// test compiles them into their package, also when it is another package, such
// as an external test, that is compiled against it. What an identifier refers to
// can then differ in two ways only:
//
//   - A selection x.f that finds f in an embedded field finds a method f that a
//     test file declares, if its type is embedded less deeply. So does a call
//     x.f of a generic function for the type argument.
//   - A name that is not declared in the package or the file is predeclared. A
//     test file may declare it in the package.
//
// Everything else that a test file declares is new, and only a dynamic call or a
// decoder leads to it. Test files are parsed, not type-checked, whatever their
// build constraints say, and only those of packages that a question is about.
type testBuild struct {
	pkgs    map[*types.Package]*packages.Package
	files   map[*types.Package]*testDecls
	changed map[*ssa.Function]string // what function itself says
}

// testDecls is what the in-package test files of one package declare, each with
// its position.
type testDecls struct {
	methods map[string]map[string]string // type -> types.Id of the method
	names   map[string]string            // declared in the package scope
	uses    map[string]bool              // predeclared names in the other files
	err     string                       // why a file could not be read, or ""
}

func newTestBuild(prog *load.Program) *testBuild {
	b := &testBuild{pkgs: map[*types.Package]*packages.Package{}, files: map[*types.Package]*testDecls{}, changed: map[*ssa.Function]string{}}
	packages.Visit(prog.Packages, nil, func(p *packages.Package) { b.pkgs[p.Types] = p })
	return b
}

// change says what in the function around fn, or in one that it leads to by
// static calls and function values, refers to something else in a test build, or
// returns "". These are all the functions whose bodies a decision about storage
// allocated in fn can rest on: what it cannot follow it declines.
func (b *testBuild) change(fn *ssa.Function) string {
	// A function literal in a package variable is inside the package initialiser,
	// which has no syntax and no part in what the literal does.
	for fn.Parent() != nil && fn.Parent().Syntax() != nil {
		fn = fn.Parent()
	}
	if d := b.of(pkgOf(fn)); d != nil {
		for _, name := range emitted {
			if at := d.names[name]; at != "" {
				return "the rewrite may use " + name + ", which " + at + " declares"
			}
		}
	}
	seen := map[*ssa.Function]bool{fn: true}
	for queue := []*ssa.Function{fn}; len(queue) > 0; queue = queue[1:] {
		f := queue[0]
		if _, known := b.changed[f]; !known {
			b.changed[f] = b.function(f)
		}
		if why := b.changed[f]; why != "" {
			return why
		}
		for _, block := range f.Blocks {
			for _, ins := range block.Instrs {
				for _, op := range ins.Operands(nil) {
					if g, ok := (*op).(*ssa.Function); ok && !seen[g] {
						seen[g] = true
						queue = append(queue, g)
					}
				}
			}
		}
	}
	return ""
}

// function is change for the source and the type arguments of fn alone.
func (b *testBuild) function(fn *ssa.Function) string {
	for _, t := range fn.TypeArgs() {
		if why := b.argument(t); why != "" {
			return fn.String() + ": " + why
		}
	}
	p := b.pkgs[pkgOf(fn)]
	if p == nil || fn.Syntax() == nil {
		return ""
	}
	d := b.of(p.Types)
	if d.err != "" {
		return d.err
	}
	for _, name := range slices.Sorted(maps.Keys(d.names)) {
		if d.uses[name] {
			return "package " + p.PkgPath + " uses the predeclared " + name + ", and " + d.names[name] + " declares another"
		}
	}
	why := ""
	ast.Inspect(fn.Syntax(), func(n ast.Node) bool {
		if e, ok := n.(*ast.SelectorExpr); ok && why == "" {
			if s := p.TypesInfo.Selections[e]; s != nil {
				if at := b.hidden(s.Recv(), len(s.Index())-1, s.Obj().Id()); at != "" {
					why = types.ExprString(e) + " at " + p.Fset.Position(e.Sel.Pos()).String() + " is " + s.Obj().String() + " here and what " + at + " declares in a test build"
				}
			}
		}
		return why == ""
	})
	return why
}

// argument says which promoted method of the type argument t a test file hides.
// Generic code may call it.
func (b *testBuild) argument(t types.Type) string {
	why := ""
	b.embedded(t, -1, func(n *types.TypeName, depth int) bool {
		d := b.of(n.Pkg())
		if d == nil {
			return true
		}
		why = d.err
		for _, id := range slices.Sorted(maps.Keys(d.methods[n.Name()])) {
			name := id[strings.LastIndexByte(id, '.')+1:]
			if obj, index, _ := types.LookupFieldOrMethod(pointerTo(t), true, n.Pkg(), name); obj != nil && len(index)-1 > depth {
				why = "in a test build, " + name + " of the type argument " + t.String() + " is what " + d.methods[n.Name()][id] + " declares"
				break
			}
		}
		return why == ""
	})
	return why
}

// hidden returns the position of a method with the given types.Id that a test
// file declares on t or on a type that t embeds less than depth levels deep.
func (b *testBuild) hidden(t types.Type, depth int, id string) string {
	at := ""
	b.embedded(t, depth, func(n *types.TypeName, _ int) bool {
		if d := b.of(n.Pkg()); d != nil {
			at = d.err
			if m := d.methods[n.Name()][id]; m != "" {
				at = m
			}
		}
		return at == ""
	})
	return at
}

// decoder says which type in a value of type t gets a decoding method from a
// test file: the decoder hands it a pointer into the value.
func (b *testBuild) decoder(t types.Type) string {
	why := ""
	seen := map[types.Type]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		t = types.Unalias(t)
		if seen[t] || why != "" {
			return
		}
		seen[t] = true
		if n, ok := t.(*types.Named); ok {
			if d := b.of(n.Obj().Pkg()); d != nil {
				why = d.err
				for _, id := range typedreset.DecoderMethods {
					if at := d.methods[n.Obj().Name()][id]; at != "" {
						why = at + " declares " + n.Obj().Name() + "." + id + ", which a decoder calls in a test build"
					}
				}
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Struct:
			for f := range u.Fields() {
				walk(f.Type())
			}
		case *types.Slice:
			walk(u.Elem())
		case *types.Array:
			walk(u.Elem())
		case *types.Pointer:
			walk(u.Elem())
		case *types.Map:
			walk(u.Key())
			walk(u.Elem())
		}
	}
	walk(t)
	return why
}

// embedded calls f for the type that t is or points to and for every type it
// embeds, with the number of embedded fields on the way, until f returns false
// or the number is depth. A negative depth is no limit.
func (b *testBuild) embedded(t types.Type, depth int, f func(n *types.TypeName, depth int) bool) {
	seen := map[types.Type]bool{}
	for d, level := 0, []types.Type{t}; len(level) > 0 && d != depth; d++ {
		var next []types.Type
		for _, t := range level {
			t = types.Unalias(t)
			if p, ok := t.(*types.Pointer); ok {
				t = types.Unalias(p.Elem())
			}
			if seen[t] {
				continue
			}
			seen[t] = true
			// A type declared in a function has no methods of its own.
			if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Parent() == n.Obj().Pkg().Scope() && !f(n.Obj(), d) {
				return
			}
			if s, ok := t.Underlying().(*types.Struct); ok {
				for f := range s.Fields() {
					if f.Embedded() {
						next = append(next, f.Type())
					}
				}
			}
		}
		level = next
	}
}

func pointerTo(t types.Type) types.Type {
	if _, ok := types.Unalias(t).(*types.Pointer); ok || types.IsInterface(t) {
		return t
	}
	return types.NewPointer(t)
}

// pkgOf is the package that has the source of fn, or nil.
func pkgOf(fn *ssa.Function) *types.Package {
	for ; fn != nil; fn = fn.Origin() {
		if fn.Pkg != nil {
			return fn.Pkg.Pkg
		}
	}
	return nil
}

// of reads the in-package test files of p. It returns nil if there is no such
// package, as for predeclared types.
func (b *testBuild) of(p *types.Package) *testDecls {
	pkg := b.pkgs[p]
	if pkg == nil {
		return nil
	}
	d := b.files[p]
	if d == nil {
		d = &testDecls{methods: map[string]map[string]string{}, names: map[string]string{}, uses: map[string]bool{}}
		b.files[p] = d
		d.read(pkg)
	}
	return d
}

func (d *testDecls) read(p *packages.Package) {
	if len(p.GoFiles) == 0 {
		if p.PkgPath != "unsafe" {
			d.err = "the files of package " + p.PkgPath + " are not known"
		}
		return
	}
	dir := filepath.Dir(p.GoFiles[0])
	entries, err := os.ReadDir(dir)
	if err != nil {
		d.err = "the test files of package " + p.PkgPath + " could not be listed: " + err.Error()
		return
	}
	fset := token.NewFileSet()
	var decls []ast.Decl
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, "_test.go") || name[0] == '_' || name[0] == '.' {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			d.err = "a test file could not be read: " + err.Error()
			return
		}
		if f.Name.Name == p.Name { // otherwise it is of the external test package
			decls = append(decls, f.Decls...)
		}
	}
	if len(decls) == 0 {
		return
	}
	at := func(n ast.Node) string { return fset.PositionFor(n.Pos(), false).String() }
	specs := map[string]*ast.TypeSpec{}
	for _, decl := range decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil {
				d.names[decl.Name.Name] = at(decl.Name)
			}
		case *ast.GenDecl:
			for _, s := range decl.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					d.names[s.Name.Name] = at(s.Name)
					specs[s.Name.Name] = s
				case *ast.ValueSpec:
					for _, id := range s.Names {
						d.names[id.Name] = at(id)
					}
				}
			}
		}
	}
	for _, decl := range decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
			continue
		}
		t := receiver(fn.Recv.List[0].Type, p.Types.Scope(), specs)
		if d.methods[t] == nil {
			d.methods[t] = map[string]string{}
		}
		d.methods[t][types.Id(p.Types, fn.Name.Name)] = at(fn.Name)
	}
	for _, obj := range p.TypesInfo.Uses {
		if obj != nil && types.Universe.Lookup(obj.Name()) == obj {
			d.uses[obj.Name()] = true
		}
	}
}

// receiver names the type that a receiver expression of a test file stands for.
// The name may be that of an alias, in the package or in the test files.
func receiver(e ast.Expr, scope *types.Scope, specs map[string]*ast.TypeSpec) string {
	for range len(specs) + 1 {
		name := ""
		ast.Inspect(e, func(n ast.Node) bool { // *T, (T), T[P]: T is the first name
			if id, ok := n.(*ast.Ident); ok && name == "" {
				name = id.Name
			}
			return name == ""
		})
		if obj, ok := scope.Lookup(name).(*types.TypeName); ok {
			t := types.Unalias(obj.Type())
			if p, ok := t.(*types.Pointer); ok {
				t = types.Unalias(p.Elem())
			}
			if n, ok := t.(*types.Named); ok {
				return n.Obj().Name()
			}
			return name
		}
		if s := specs[name]; s == nil || !s.Assign.IsValid() {
			return name
		} else {
			e = s.Type
		}
	}
	return ""
}

// inTestBuild withdraws the authorisation of d if code that it rests on calls
// something else in a test build.
func (a *Authority) inTestBuild(d *ownership.Decision, op ownership.Operation, assumes []string, position string) {
	if a.tests == nil {
		a.tests = newTestBuild(a.ctx.Prog)
	}
	why := a.tests.change(op.At.Parent())
	if v, ok := op.At.(ssa.Value); ok && why == "" && slices.Contains(assumes, ownership.DecoderNoRetain) {
		why = a.tests.decoder(v.Type())
	}
	if why != "" {
		d.Decline(ownership.Obligation{Name: "same_callees_in_test_build", Blockers: []ownership.Blocker{{
			Name: TestFilesChangeCallee, Source: "loopown.testbuild", Position: position, Detail: why,
		}}})
	}
}

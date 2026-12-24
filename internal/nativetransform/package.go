package nativetransform

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"iter"
	"maps"
	"path/filepath"
	"slices"
)

// SourceFile is one file of the package to instrument. Name is its base name.
type SourceFile struct {
	Name string
	Src  []byte
}

// TransformPackage instruments the files of one package together and returns
// one result per file, in the same order. The files share one tracker, which
// the first one declares, and what is known about the package's functions and
// variables does not depend on the file that declares them.
// opts.Filename is ignored.
func TransformPackage(files []SourceFile, opts TransformOptions) []*TransformResult {
	fset := token.NewFileSet()
	results := make([]*TransformResult, len(files))
	pkg := make([]*transformer, len(files))
	// Maps the whole package shares.
	shared := transformer{
		allocFuncs:      map[string]bool{},
		planDone:        map[PlannedRelease]bool{},
		planGapSeen:     map[PlannedRelease]bool{},
		calleePlans:     map[declKey]map[string][]PlannedRelease{},
		crossHandled:    map[PlannedRelease]bool{},
		crossBound:      map[PlannedRelease]bool{},
		planReturnFuncs: map[declKey]bool{},
		locals:          map[*ast.FuncDecl]map[string]*local{},
		ends:            map[ast.Node]token.Pos{},
		stamps:          map[ast.Stmt]bool{},
	}
	failed := false
	for i, f := range files {
		results[i] = &TransformResult{}
		file, err := parser.ParseFile(fset, f.Name, f.Src, parser.ParseComments)
		if err != nil {
			results[i].Errors = []error{fmt.Errorf("parse: %w", err)}
			failed = true
			continue
		}
		t := shared
		t.fset, t.file, t.files, t.opts = fset, file, pkg, opts
		t.opts.Filename = f.Name
		t.tracked, t.globalTracked, t.packageTracked = map[string]bool{}, map[string]bool{}, map[string]bool{}
		t.unscoped = map[int]string{}
		pkg[i] = &t
	}
	if failed || len(files) == 0 {
		return results
	}
	misplaced := misplacedLines(pkg)
	transformFiles(pkg)
	if opts.PlanMutate == "before" && !slices.ContainsFunc(pkg, func(t *transformer) bool { return t.planMoved > 0 }) {
		pkg[0].unsupported = append(pkg[0].unsupported, "the seeded plan before moved no release")
	}
	for i, t := range pkg {
		results[i] = t.result(files[i].Src)
		if misplaced[i] != "" {
			results[i].Unsupported = append(results[i].Unsupported, misplaced[i])
			results[i].Unobserved++
		}
	}
	return results
}

// misplacedLines returns a gap for each file in which a //line directive gives
// code a position in another file of the package. Plans and events name code
// by position, so a plan for one of the two could be checked on the other.
func misplacedLines(files []*transformer) []string {
	names := map[string]bool{}
	for _, t := range files {
		names[t.opts.Filename] = true
	}
	gaps := make([]string, len(files))
	for i, t := range files {
		ast.Inspect(t.file, func(n ast.Node) bool {
			if n == nil || gaps[i] != "" {
				return false
			}
			if name := filepath.Base(t.fset.Position(n.Pos()).Filename); name != t.opts.Filename && names[name] {
				at := t.fset.PositionFor(n.Pos(), false)
				gaps[i] = fmt.Sprintf("%s:%d: a //line directive places this code in %s, another file of the package: plans and events there may refer to either", at.Filename, at.Line, name)
			}
			return true
		})
	}
	return gaps
}

// transformFiles instruments the files of one package. Everything that reads
// other files' declarations runs before the first file is rewritten.
func transformFiles(files []*transformer) {
	asts := make([]*ast.File, len(files))
	for i, t := range files {
		asts[i] = t.file
	}
	names := resolveNames(files[0].fset, asts)
	for _, t := range files {
		t.names = names
		t.conditional = map[*ast.BinaryExpr][]ast.Stmt{}
		t.collectLeaving()
	}
	scopeFunctions(files)
	for _, t := range files {
		t.countStaticSites()
		t.collectAppends()
		t.indexPlan()
	}
	files[0].collectAllocFuncs() // into the shared map
	for _, t := range files {
		t.prescanCrossPlans()
	}
	for _, t := range files {
		t.collectChanVars()
		t.collectGlobalTracked()
	}
	sharePackageVars(files)
	references := names.packageReferences(asts)
	for _, t := range files {
		t.scopedGlobals, t.scopedPackage = maps.Clone(t.globalTracked), maps.Clone(t.packageTracked)
		for _, name := range references {
			t.globalTracked[name], t.packageTracked[name] = true, true
		}
	}

	seeds := releasesAfterCalls(files)
	for i, t := range files {
		t.noteUnmodelledSync()
		t.registerPlaced()
		receives := t.rewriteReceives()
		if i == 0 || receives {
			t.addImport(t.opts.TrackerPkg)
		}
	}
	files[0].addTrackerDecl()

	for _, t := range files {
		for _, decl := range t.file.Decls {
			if d, ok := decl.(*ast.FuncDecl); ok {
				t.transformFuncDecl(d)
			}
		}
	}
	for _, s := range seeds {
		s.place()
	}
	for _, t := range files {
		t.reportUntrackedAppends()
		t.wrapLeaving()
		if t.runtime && !t.hasImport(t.opts.TrackerPkg) {
			t.addImport(t.opts.TrackerPkg)
		}
	}
}

// packageDecls yields the declarations of every file of the package.
func (t *transformer) packageDecls() iter.Seq[ast.Decl] {
	return func(yield func(ast.Decl) bool) {
		for _, f := range t.files {
			for _, d := range f.file.Decls {
				if !yield(d) {
					return
				}
			}
		}
	}
}

// sharePackageVars makes the tracked and channel variables of the package
// known in the files that do not assign them. Only package-level variables are
// shared: a local of one file means nothing in another. Tracking is by name,
// so a file where a local hides the variable does not track it and reports a
// gap instead of observing the wrong variable.
func sharePackageVars(files []*transformer) {
	declared := map[string]bool{}
	for d := range files[0].packageDecls() {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.VAR {
			for _, spec := range gd.Specs {
				for _, name := range spec.(*ast.ValueSpec).Names {
					declared[name.Name] = true
				}
			}
		}
	}
	tracked, chans := map[string]bool{}, map[string]bool{}
	for _, t := range files {
		for name := range t.chanVars {
			if declared[name] {
				chans[name] = true
			}
		}
		for _, d := range t.file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			// The statements collectGlobalTracked looks at.
			for _, stmt := range fn.Body.List {
				as, ok := stmt.(*ast.AssignStmt)
				if !ok || !t.stmtContainsAllocation(as) {
					continue
				}
				for i, l := range as.Lhs {
					if id, ok := l.(*ast.Ident); ok && !assignsArray(as, i) && declared[id.Name] && !t.isLocal(id) {
						tracked[id.Name] = true
					}
				}
			}
		}
	}
	for _, t := range files {
		maps.Copy(t.chanVars, chans)
		uses, hidden := map[string]*ast.Ident{}, map[string]bool{}
		var visit func(n ast.Node) bool
		visit = func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.StructType, *ast.InterfaceType:
				return false // field and method names hide nothing
			case *ast.SelectorExpr:
				ast.Inspect(n.X, visit)
				return false // nor is the selected name the variable
			case *ast.Ident:
				switch {
				case !tracked[n.Name] || t.globalTracked[n.Name]:
				case t.isLocal(n):
					hidden[n.Name] = true
				case uses[n.Name] == nil:
					uses[n.Name] = n
				}
			}
			return true
		}
		ast.Inspect(t.file, visit)
		for _, name := range slices.Sorted(maps.Keys(uses)) {
			if hidden[name] {
				t.noteUnsupported(uses[name], "package variable "+name+" is not tracked in this file, where a local has the same name")
			} else {
				t.globalTracked[name], t.packageTracked[name] = true, true
			}
		}
	}
}

// isLocal reports whether id refers to something declared inside a function
// of the file. A name no file declares is unresolved.
func (t *transformer) isLocal(id *ast.Ident) bool {
	return id.Obj != nil && !slices.ContainsFunc(t.files, func(f *transformer) bool {
		return f.file.Scope.Lookup(id.Name) == id.Obj
	})
}

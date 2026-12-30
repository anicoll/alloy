package driver

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/lower"
	"github.com/anicoll/alloy/mod"
	"github.com/anicoll/alloy/own"
	"github.com/anicoll/alloy/parser"
	"github.com/anicoll/alloy/std"
)

// Analysis is the front end's view of the package around one file, for editor
// tools. It is made even when the program has errors.
type Analysis struct {
	// Diags are the errors. A declaration with a syntax error in it gets no
	// type errors, which would mostly be echoes.
	Diags []diag.Diag
	Info  *check.Info
	// Files are the parsed user files, Sources their text and that of every std
	// file, by the path positions use.
	Files   []*ast.File
	Sources map[string][]byte
	Std     map[string][]*ast.File // parsed std packages; "prelude" included

	dirs  map[importSite]string // of packages imported by their full path
	cache string                // of modules, when the program has an alloy.mod
}

// PackageDir is the directory of the package that the files of dir import by
// the full path imp, or "".
func (a *Analysis) PackageDir(dir, imp string) string { return a.dirs[importSite{dir, imp}] }

// Downloaded reports whether a file is one of a downloaded module, which can't
// be changed.
func (a *Analysis) Downloaded(file string) bool {
	return a.cache != "" && strings.HasPrefix(file, a.cache+string(filepath.Separator))
}

var stdCache struct {
	once    sync.Once
	prelude []*ast.File
	std     map[string][]*ast.File
	sources map[string][]byte
}

// preludeCache holds the parsed prelude, parsed once per process. It is
// separate from stdCache so the build path, which needs only the prelude
// for a program importing no std packages, does not pay for parsing
// every std package on its first call.
var preludeCache struct {
	once    sync.Once
	files   []*ast.File
	sources map[string][]byte
}

// parsedPrelude parses the prelude files once. Callers share the trees:
// the checker doesn't change them (see parsedStd). The returned slice
// is the cache's; callers must not append to it.
func parsedPrelude() []*ast.File {
	preludeCache.once.Do(func() {
		preludeCache.sources = map[string][]byte{}
		var d diag.List
		_ = fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !source(p) || path.Dir(p) != "prelude" {
				return err
			}
			src, err := fs.ReadFile(std.FS, p)
			if err != nil {
				return err
			}
			name := "std/" + p
			preludeCache.files = append(preludeCache.files, parser.ParseFile(name, src, &d))
			preludeCache.sources[name] = src
			return nil
		})
	})
	return preludeCache.files
}

// parsedStd parses the embedded packages once. The checker doesn't change the
// trees, so analyses share them.
func parsedStd() {
	stdCache.once.Do(func() {
		stdCache.std, stdCache.sources = map[string][]*ast.File{}, map[string][]byte{}
		stdCache.prelude = parsedPrelude()
		for k, v := range preludeCache.sources {
			stdCache.sources[k] = v
		}
		var d diag.List
		fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !source(p) || path.Dir(p) == "prelude" {
				return err
			}
			src, err := fs.ReadFile(std.FS, p)
			if err != nil {
				return err
			}
			name := "std/" + p
			f := parser.ParseFile(name, src, &d)
			stdCache.sources[name] = src
			dir := path.Dir(p)
			stdCache.std[dir] = append(stdCache.std[dir], f)
			return nil
		})
	})
}

// stdImportsCache caches neededStd's scan of the std sources: which std
// packages each one imports. The embedded sources never change, so the
// scan runs once per process instead of on every build.
var stdImportsCache struct {
	once    sync.Once
	imports map[string][]string
	ok      bool // false when a file's imports could not be scanned
}

// parsedStdImports scans the std sources for their imports, once. The
// returned map is the cache's; callers must not change it.
func parsedStdImports() (map[string][]string, bool) {
	stdImportsCache.once.Do(func() {
		stdImportsCache.imports = map[string][]string{}
		stdImportsCache.ok = true
		err := fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !source(p) || path.Dir(p) == "prelude" {
				return err
			}
			src, err := fs.ReadFile(std.FS, p)
			if err != nil {
				return err
			}
			paths, ok := scanImports(src)
			if !ok {
				return errScanImports
			}
			dir := path.Dir(p)
			stdImportsCache.imports[dir] = append(stdImportsCache.imports[dir], paths...)
			return nil
		})
		if err != nil {
			stdImportsCache.ok = false
		}
	})
	return stdImportsCache.imports, stdImportsCache.ok
}

type analyzer struct {
	overlay map[string][]byte // unsaved files, by absolute path
	a       *Analysis
	d       diag.List
	in      check.Input
}

func (z *analyzer) read(name string) ([]byte, error) {
	if b, ok := z.overlay[name]; ok {
		return b, nil
	}
	return os.ReadFile(name)
}

// names lists the source files of a directory, on disk or only in the overlay.
func (z *analyzer) names(dir string) []string {
	seen := map[string]bool{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".alloy") {
			seen[filepath.Join(dir, e.Name())] = true
		}
	}
	for p := range z.overlay {
		if filepath.Dir(p) == dir && strings.HasSuffix(p, ".alloy") {
			seen[p] = true
		}
	}
	var out []string
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func (z *analyzer) parse(name string) *ast.File {
	src, err := z.read(name)
	if err != nil {
		return nil
	}
	z.a.Sources[name] = src
	f := parser.ParseFile(name, src, &z.d)
	z.a.Files = append(z.a.Files, f)
	return f
}

func hasMain(f *ast.File) bool {
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name == "main" {
			return true
		}
	}
	return false
}

// checkProgram is replaced by the test of what a crash of the checker leaves.
var checkProgram = check.Check

// Analyze checks the package that file belongs to: the .alloy files of its
// directory and what they import, or the file alone when the directory holds
// several programs. overlay gives the text of files that aren't saved. file and
// the overlay's keys are absolute paths.
func Analyze(file string, overlay map[string][]byte) (a *Analysis) {
	parsedStd()
	a = &Analysis{Info: &check.Info{}, Sources: map[string][]byte{}, Std: map[string][]*ast.File{"prelude": stdCache.prelude}}
	for k, v := range stdCache.std {
		a.Std[k] = v
	}
	for k, v := range stdCache.sources {
		a.Sources[k] = v
	}
	z := &analyzer{overlay: overlay, a: a, in: check.Input{Prelude: stdCache.prelude, Std: stdCache.std, User: map[string][]*ast.File{}, Info: a.Info}}
	var syntax []diag.Diag
	defer func() {
		// Half-written code must not take the editor's server down.
		if r := recover(); r != nil {
			// The parse errors are what most likely explains it.
			a.Diags = append(slices.Clone(syntax), z.d.Diags...)
			a.Diags = append(a.Diags, diag.Diag{Pos: ast.Pos{File: file, Line: 1, Col: 1}, Msg: fmt.Sprintf("the compiler crashed on this file: %v", r)})
		}
	}()

	dir := filepath.Dir(file)
	this := z.parse(file)
	if this == nil {
		return a
	}
	main := []*ast.File{this}
	alone := false
	var others []*ast.File
	for _, name := range z.names(dir) {
		if name == file || testSource(name) && !testSource(file) {
			continue
		}
		n := len(z.a.Files)
		nd := len(z.d.Diags)
		f := z.parse(name)
		if f == nil {
			continue
		}
		if hasMain(f) && hasMain(this) {
			alone = true
			z.a.Files, z.d.Diags = z.a.Files[:n], z.d.Diags[:nd]
			continue
		}
		others = append(others, f)
	}
	// Among several programs in one directory, this file is one on its own.
	if alone {
		z.a.Files = []*ast.File{this}
		var ds []diag.Diag
		for _, x := range z.d.Diags {
			if x.Pos.File == file {
				ds = append(ds, x)
			}
		}
		z.d.Diags = ds
	} else {
		for _, f := range others {
			if f.Package == this.Package {
				main = append(main, f)
			}
		}
	}
	z.in.User[""] = main
	read := func(dir string) []*ast.File {
		var files []*ast.File
		for _, name := range z.names(dir) {
			if !testSource(name) {
				if f := z.parse(name); f != nil {
					files = append(files, f)
				}
			}
		}
		return files
	}
	queue := []string{""}
	project, err := mod.Load(dir)
	if err == nil && project != nil {
		a.cache, queue = project.Cache, nil
		a.dirs, err = loadModules(project, &z.in, dir, read)
	}
	if err != nil {
		// The imports that need the project say what is wrong with it. The
		// others are resolved as far as they can be.
		z.in.Imports = map[check.Import]check.Imported{}
		for _, f := range main {
			for _, im := range f.Imports {
				if mod.IsModuleImport(im.Path) {
					z.in.Imports[check.Import{Path: im.Path}] = check.Imported{Err: err.Error()}
				}
			}
		}
		queue = []string{""}
	}
	for i := 0; i < len(queue); i++ {
		from := queue[i]
		for _, f := range z.in.User[from] {
			for _, im := range f.Imports {
				if !strings.HasPrefix(im.Path, ".") {
					continue
				}
				key := path.Join(from, im.Path)
				if key == "." {
					key = ""
				}
				if _, ok := z.in.User[key]; ok {
					continue
				}
				if files := read(filepath.Join(dir, filepath.FromSlash(key))); len(files) > 0 {
					z.in.User[key] = files
					queue = append(queue, key)
				}
			}
		}
	}

	syntax = append(syntax, z.d.Diags...)
	z.d.Diags = nil
	hp := checkProgram(&z.in, &z.d)
	if hp != nil && len(syntax) == 0 && len(z.d.Diags) == 0 {
		p := lower.LowerDiag(hp, &z.d)
		if len(z.d.Diags) == 0 {
			own.Check(p, &z.d)
		}
	}
	a.Diags = syntax
	for _, x := range z.d.Diags {
		// A library on its own has no main, and tests replace it.
		if this.Package != "main" && x.Msg == "function main is not declared in the main package" {
			continue
		}
		if !a.inBrokenDecl(x.Pos, syntax) {
			a.Diags = append(a.Diags, x)
		}
	}
	a.Diags = append(a.Diags, importErrors(&z.in, a.Diags)...)
	return a
}

// inBrokenDecl reports whether pos is in a declaration that didn't parse.
func (a *Analysis) inBrokenDecl(pos ast.Pos, syntax []diag.Diag) bool {
	if len(syntax) == 0 {
		return false
	}
	// The lines of the declaration around l start at a line with no
	// indentation and end before the next one.
	lines := strings.Split(string(a.Sources[pos.File]), "\n")
	start := func(l int) int {
		for l = min(l, len(lines)); l > 1; l-- {
			if s := lines[l-1]; strings.HasPrefix(s, "func") || strings.HasPrefix(s, "type") || strings.HasPrefix(s, "const") || strings.HasPrefix(s, "import") {
				break
			}
		}
		return l
	}
	at := start(pos.Line)
	for _, s := range syntax {
		if s.Pos.File == pos.File && start(s.Pos.Line) == at {
			return true
		}
	}
	return false
}

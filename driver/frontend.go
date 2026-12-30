package driver

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/lower"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/mod"
	"github.com/anicoll/alloy/opt"
	"github.com/anicoll/alloy/own"
	"github.com/anicoll/alloy/parser"
	"github.com/anicoll/alloy/std"
)

type stage int

const (
	stageCheck stage = iota // report errors only
	stageAll                // produce optimised MIR
)

type loader struct {
	d     diag.List
	in    check.Input
	tests bool // the main package includes its _test.alloy files
	// stdImp and stdPkg record a std package loaded from disk in a
	// test run's input directory (see partitionStdSiblings): its
	// import path and declared package name. Empty when none loaded.
	stdImp string
	stdPkg string
}

func (l *loader) parse(name string, src []byte) *ast.File { return parser.ParseFile(name, src, &l.d) }

func source(name string) bool {
	return strings.HasSuffix(name, ".alloy") && !strings.HasSuffix(name, "_test.alloy")
}

func testSource(name string) bool { return strings.HasSuffix(name, "_test.alloy") }

// embeddedPrelude gives the loader the prelude, which is always needed.
// The trees are parsed once per process and shared between builds: the
// checker doesn't change them (see parsedStd). The pointers are copied
// into the loader's own slice, so nothing here appends into the cache's.
// It runs before the user's packages are loaded: loadModules counts
// prelude type names when it gives packages prefixes.
func (l *loader) embeddedPrelude() error {
	l.in.Prelude = append(l.in.Prelude, parsedPrelude()...)
	return nil
}

// embedded parses the non-prelude std packages in needed; a nil needed
// parses every one of them. The checker picks what is imported, and
// findPackage only looks up a package that is imported, so a package
// that nothing imports need not be parsed at all: parsing all 85 files
// cost a fixed ~22 ms on every build.
func (l *loader) embedded(needed map[string]bool) error {
	// A package already in Std was loaded from disk and wins over the
	// embedded copy. Snapshot it first: the walk itself fills Std.
	disk := map[string]bool{}
	for dir, files := range l.in.Std {
		if len(files) > 0 {
			disk[dir] = true
		}
	}
	return fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !source(p) {
			return err
		}
		dir := path.Dir(p)
		if dir == "prelude" || (needed != nil && !needed[dir]) || disk[dir] {
			return nil
		}
		src, err := fs.ReadFile(std.FS, p)
		if err != nil {
			return err
		}
		l.in.Std[dir] = append(l.in.Std[dir], l.parse("std/"+p, src))
		return nil
	})
}

// stdNames lists the import path of every std package, from the
// tree alone: no file is read, let alone parsed. The checker needs
// the whole list for its missing-import hints even though only the
// imported packages are parsed into Std.
func stdNames() map[string]bool {
	names := map[string]bool{}
	_ = fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && source(p) {
			if dir := path.Dir(p); dir != "prelude" {
				names[dir] = true
			}
		}
		return nil
	})
	return names
}

// resolveStdImport reports the std import path of the package pkg in directory
// dir. It has one only if dir is that package's own directory in the std tree
// this compiler was built from, reached by whatever path: a directory's name,
// or a std tree somewhere else, gives no std privilege.
func (l *loader) resolveStdImport(dir, pkg string) (string, bool) {
	root := std.Dir()
	here, err := os.Stat(dir)
	if root == "" || err != nil {
		return "", false
	}
	for _, imp := range slices.Sorted(maps.Keys(l.in.StdNames)) {
		if path.Base(imp) != pkg {
			continue
		}
		if there, err := os.Stat(filepath.Join(root, filepath.FromSlash(imp))); err == nil && os.SameFile(here, there) {
			return imp, true
		}
	}
	return "", false
}

// otherStdTree reports the std tree that dir is the directory of std package pkg
// in, if it is one, also one without Go files to build a compiler from. A std
// tree is known by its prelude and embed.go.
func (l *loader) otherStdTree(dir, pkg string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	paths := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		paths = append(paths, real)
	}
	for _, imp := range slices.Sorted(maps.Keys(l.in.StdNames)) {
		if path.Base(imp) != pkg {
			continue
		}
		for _, p := range paths {
			root, ok := strings.CutSuffix(p, string(filepath.Separator)+filepath.FromSlash(imp))
			if !ok {
				continue
			}
			prelude, _ := filepath.Glob(filepath.Join(root, "prelude", "*.alloy"))
			if _, err := os.Stat(filepath.Join(root, "embed.go")); err == nil && len(prelude) > 0 {
				return root, true
			}
		}
	}
	return "", false
}

// partitionStdSiblings splits a test run's input directory by declared
// package. Files declaring main stay in the user load. Files declaring
// one other package P move into Std under P's import path, library and
// _test.alloy alike, when P resolves to a std package: they then load
// from disk at std privilege instead of the embedded copy. When P does
// not resolve, every file stays in the user load merged as before, so
// a non-std package's white-box tests keep working.
func (l *loader) partitionStdSiblings(dir string, files []*ast.File) ([]*ast.File, error) {
	pkg := ""
	for _, f := range files {
		if f == nil || f.Package == "" || f.Package == "main" {
			continue
		}
		if pkg == "" {
			pkg = f.Package
		} else if pkg != f.Package {
			return files, nil // more than one other package: leave merged
		}
	}
	if pkg == "" {
		return files, nil
	}
	imp, ok := l.resolveStdImport(dir, pkg)
	if !ok {
		// Merged as the program's own, tests that import the package would get
		// the one inside alloyc and pass without running these files.
		if root, ok := l.otherStdTree(dir, pkg); ok {
			return nil, fmt.Errorf("%s: package %s of the std tree %s, which this alloyc was not built from, so it can't test these files: build alloyc from that tree (go run ./cmd/alloyc test in its checkout)", dir, pkg, root)
		}
		return files, nil
	}
	kept := make([]*ast.File, 0, len(files))
	for _, f := range files {
		if f != nil && f.Package == pkg {
			l.in.Std[imp] = append(l.in.Std[imp], f)
			continue
		}
		kept = append(kept, f)
	}
	l.stdImp, l.stdPkg = imp, pkg
	return kept, nil
}

// stdImport reports whether an import path names a std package: a plain
// path whose first part has no dot (module paths have one) and is not
// relative. "fmt" is not in std, but the checker treats it as one, so it
// is harmless to include it: no such directory is parsed.
func stdImport(imp string) bool {
	if strings.HasPrefix(imp, ".") {
		return false
	}
	first, _, _ := strings.Cut(imp, "/")
	return !strings.Contains(first, ".")
}

// scanImports lists the paths of a std file's import declarations without
// parsing it: `import "x"` or a parenthesised block of them. Quoted
// strings are the paths. ok is false for an unterminated block, where
// guessing would be unsafe.
func scanImports(src []byte) (paths []string, ok bool) {
	inBlock := false
	quoted := func(s string) {
		for {
			i := strings.IndexByte(s, '"')
			if i < 0 {
				return
			}
			j := strings.IndexByte(s[i+1:], '"')
			if j < 0 {
				return
			}
			paths = append(paths, s[i+1:i+1+j])
			s = s[i+1+j+1:]
		}
	}
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		if inBlock {
			if i := strings.Index(t, "//"); i >= 0 {
				t = strings.TrimSpace(t[:i])
			}
			if t == "" {
				continue
			}
			if i := strings.IndexByte(t, ')'); i >= 0 {
				quoted(t[:i])
				inBlock = false
				continue
			}
			quoted(t)
			continue
		}
		if t == "import" || strings.HasPrefix(t, "import ") || strings.HasPrefix(t, "import\t") {
			if i := strings.Index(t, "//"); i >= 0 {
				t = strings.TrimSpace(t[:i])
			}
			rest := strings.TrimSpace(t[len("import"):])
			if strings.HasPrefix(rest, "(") {
				if i := strings.IndexByte(rest, ')'); i >= 0 {
					quoted(rest[1:i])
				} else {
					inBlock = true
					quoted(rest[1:])
				}
			} else {
				quoted(rest)
			}
		}
	}
	return paths, !inBlock
}

// neededStd returns the std packages a program needs: the imports of
// every parsed user file, plus what those packages import, in turn.
// It scans std sources for imports instead of parsing them, once per
// process (see parsedStdImports). Any file whose imports cannot be
// scanned makes it return nil (parse all).
func (l *loader) neededStd() map[string]bool {
	imports, scanned := parsedStdImports()
	if !scanned {
		return nil
	}
	needed := map[string]bool{}
	queue := []string{}
	for _, files := range l.in.User {
		for _, f := range files {
			if f == nil {
				continue
			}
			for _, im := range f.Imports {
				if stdImport(im.Path) {
					queue = append(queue, im.Path)
				}
			}
		}
	}
	// A std package loaded from disk brings its own imports, which
	// may differ from the embedded copy's.
	for _, files := range l.in.Std {
		for _, f := range files {
			if f == nil {
				continue
			}
			for _, im := range f.Imports {
				if stdImport(im.Path) {
					queue = append(queue, im.Path)
				}
			}
		}
	}
	for len(queue) > 0 {
		imp := queue[0]
		queue = queue[1:]
		if needed[imp] {
			continue
		}
		needed[imp] = true
		for _, next := range imports[imp] {
			if stdImport(next) {
				queue = append(queue, next)
			}
		}
	}
	return needed
}

var errScanImports = errors.New("unterminated import block")

// dirFiles parses the package in a directory.
func (l *loader) dirFiles(dir string, withTests bool) ([]*ast.File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !source(e.Name()) && !(withTests && testSource(e.Name())) {
			continue
		}
		name := filepath.Join(dir, e.Name())
		src, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		files = append(files, l.parse(name, src))
	}
	return files, nil
}

// user loads the main package and, breadth first, the directories it imports.
// A package's key is its path from the main package's directory, or in a
// program with an alloy.mod its import path (see loadModules).
func (l *loader) user(input string) error {
	fi, err := os.Stat(input)
	if err != nil {
		return err
	}
	root := input
	var main []*ast.File
	if fi.IsDir() {
		if main, err = l.dirFiles(input, l.tests); err != nil {
			return err
		}
		if l.tests {
			// Files declaring a std package load from disk at std
			// privilege; package main files stay as user code.
			if main, err = l.partitionStdSiblings(input, main); err != nil {
				return err
			}
		}
		if len(main) == 0 && l.stdImp == "" {
			return fmt.Errorf("%s: no .alloy files", input)
		}
	} else {
		if !strings.HasSuffix(input, ".alloy") {
			return fmt.Errorf("%s: not a .alloy file or a directory", input)
		}
		src, err := os.ReadFile(input)
		if err != nil {
			return err
		}
		root = filepath.Dir(input)
		main = []*ast.File{l.parse(input, src)}
	}
	l.in.User[""] = main
	project, err := mod.Load(root)
	if err != nil {
		return err
	}
	if project != nil {
		var failed error
		_, err := loadModules(project, &l.in, root, func(dir string) []*ast.File {
			files, err := l.dirFiles(dir, false)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = err
			}
			return files
		})
		return cmp.Or(failed, err)
	}
	queue := []string{""}
	for i := 0; i < len(queue); i++ {
		from := queue[i]
		for _, f := range l.in.User[from] {
			if f == nil {
				continue
			}
			for _, im := range f.Imports {
				if !strings.HasPrefix(im.Path, ".") {
					continue
				}
				key := path.Join(from, im.Path)
				if key == "." {
					key = ""
				}
				if _, ok := l.in.User[key]; ok {
					continue
				}
				files, err := l.dirFiles(filepath.Join(root, filepath.FromSlash(key)), false)
				if err != nil || len(files) == 0 {
					continue // the checker reports the import
				}
				l.in.User[key] = files
				queue = append(queue, key)
			}
		}
	}
	return nil
}

// stdSource gives the diagnostics printer the text of a source file.
func stdSource(name string) ([]byte, bool) {
	if p, ok := strings.CutPrefix(name, "std/"); ok {
		if b, err := fs.ReadFile(std.FS, p); err == nil {
			return b, true
		}
	}
	b, err := os.ReadFile(name)
	return b, err == nil
}

// failed prints the errors collected so far.
func (l *loader) failed(o *Options) bool {
	if !l.d.HasErrors() {
		return false
	}
	l.d.Print(o.Stderr)
	return true
}

// frontend runs everything before code generation. A nil program with a nil
// error means there is nothing left to do.
func frontend(o *Options, t *timer, upTo stage) (*mir.Program, error) {
	l := &loader{in: check.Input{Std: map[string][]*ast.File{}, StdNames: stdNames(), User: map[string][]*ast.File{}}, tests: o.tests}
	l.d.Source = stdSource
	if err := l.embeddedPrelude(); err != nil {
		return nil, err
	}
	// The user's packages next: their imports decide which std
	// packages need parsing at all.
	if err := l.user(o.Input); err != nil {
		return nil, err
	}
	if o.tests {
		names, benches, err := l.testMain(o.Input)
		if err != nil {
			return nil, err
		}
		o.testNames, o.benchNames = names, benches
	} else if upTo == stageCheck {
		l.libraryMain(o.Input)
	}
	if err := l.embedded(l.neededStd()); err != nil {
		return nil, err
	}

	if o.Emit == "ast" {
		var keys []string
		for k := range l.in.User {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b bytes.Buffer
		for _, k := range keys {
			for _, f := range l.in.User[k] {
				if f != nil {
					b.WriteString(parser.Print(f))
				}
			}
		}
		if l.failed(o) {
			return nil, ErrDiagnostics
		}
		return nil, o.emitText(b.Bytes())
	}
	if l.failed(o) {
		return nil, ErrDiagnostics
	}
	t.phase("parse")
	switch {
	case o.keep: // what the packages it imports have wrong doesn't matter to Lends
		l.in.Keep = check.KeepPackage
	case upTo == stageCheck:
		l.in.Keep = check.KeepProgram
	}
	if o.funcUses != nil {
		l.in.FuncUses = o.funcUses
	}
	hp := check.Check(&l.in, &l.d)
	l.d.PrintWarnings(o.Stderr)
	if l.failed(o) || hp == nil {
		return nil, ErrDiagnostics
	}
	t.phase("check")
	for _, m := range slices.Sorted(maps.Keys(l.in.Link)) {
		for _, name := range l.in.Link[m] {
			if !slices.Contains(o.link, name) {
				o.link = append(o.link, name)
			}
		}
	}
	if o.Emit == "hir" {
		var b bytes.Buffer
		dumpHIR(&b, hp)
		return nil, o.emitText(b.Bytes())
	}
	p := lower.LowerDiag(hp, &l.d)
	if l.failed(o) {
		return nil, ErrDiagnostics
	}
	t.phase("lower")
	if err := mir.Verify(p); err != nil {
		return nil, fmt.Errorf("internal error after lowering: %w", err)
	}
	dump := func() (*mir.Program, error) {
		var b bytes.Buffer
		mir.Dump(p, &b)
		return nil, o.emitText(b.Bytes())
	}
	if o.Emit == "mir" {
		return dump()
	}
	own.Check(p, &l.d)
	if l.failed(o) {
		return nil, ErrDiagnostics
	}
	t.phase("borrow")
	if o.keep {
		return p, nil
	}
	if upTo == stageCheck {
		return nil, nil
	}
	// Unoptimised code allocates what -O1 removes, so a limit that holds in the
	// program would fail its test. Only what is called is in p, so this sees
	// calls from any package, and no method of the same name.
	if o.raiseForAllocs && p.BySym["testing.T.MaxAllocs"] != nil {
		o.Opt, o.raisedForAllocs = 1, true
	}
	if !o.NoMIROpt && o.Opt > 0 {
		own.Improve(p)
	}
	own.Elaborate(p)
	if !o.NoMIROpt {
		opt.Run(p, opt.Options{NoBoundsElim: o.Opt == 0, NoDropElide: o.Opt == 0, NoForward: o.Opt == 0, NoHoist: o.Opt == 0, NoVersion: o.noVersion, NoInline: o.Opt == 0, NoDispatch: o.Opt == 0})
	}
	if err := mir.Verify(p); err != nil {
		return nil, fmt.Errorf("internal error after optimisation: %w", err)
	}
	t.phase("opt")
	if o.Emit == "mir-opt" {
		return dump()
	}
	return p, nil
}

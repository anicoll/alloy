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
	"github.com/anicoll/alloy/target"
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
	tgt   *target.Target
	other map[string]string // pkgKey + "\x00" + name -> constraint label, for excluded files
	// stdImp and stdPkg record a std package loaded from disk in a
	// test run's input directory (see partitionStdSiblings): its
	// import path and declared package name. Empty when none loaded.
	stdImp string
	stdPkg string
}

func (l *loader) parse(name string, src []byte) *ast.File { return parser.ParseFile(name, src, &l.d) }

func source(name string) bool {
	return strings.HasSuffix(name, ".alloy") && !target.IsTest(name)
}

func testSource(name string) bool { return target.IsTest(name) }

// noteOther records the top-level names of f under its constraint label.
// A method is recorded only under its receiver-qualified name, so a
// free function of the same name elsewhere can't be blamed for a
// missing method; a method on a receiver that isn't a plain named
// type is not recorded at all.
func noteOther(other map[string]string, key string, f *ast.File, label string) {
	if other == nil || f == nil || label == "" {
		return
	}
	for _, d := range f.Decls {
		var name string
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil {
				nt, ok := d.Recv.Type.(*ast.NamedType)
				if !ok {
					continue
				}
				name = nt.Name + "." + d.Name
			} else {
				name = d.Name
			}
		case *ast.TypeDecl:
			name = d.Name
		case *ast.ConstDecl:
			name = d.Name
		}
		if name == "" || name == "_" {
			continue
		}
		k := key + "\x00" + name
		if old, dup := other[k]; dup {
			other[k] = joinLabel(old, label)
		} else {
			other[k] = label
		}
	}
}

func (l *loader) noteOther(key string, f *ast.File, label string) { noteOther(l.other, key, f, label) }

// joinLabel adds label to a ", "-joined list of distinct labels.
func joinLabel(old, label string) string {
	for _, s := range strings.Split(old, ", ") {
		if s == label {
			return old
		}
	}
	return old + ", " + label
}

// labelsFor is the sorted distinct labels recorded for key in other.
func labelsFor(other map[string]string, key string) []string {
	seen := map[string]bool{}
	var out []string
	prefix := key + "\x00"
	for k, v := range other {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		for _, s := range strings.Split(v, ", ") {
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}

// embeddedPrelude parses the prelude, which is always needed. It runs
// before the user's packages are loaded: loadModules counts prelude
// type names when it gives packages prefixes.
func (l *loader) embeddedPrelude() error {
	return fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !target.Source(p, l.tgt, false) || path.Dir(p) != "prelude" {
			return err
		}
		src, err := fs.ReadFile(std.FS, p)
		if err != nil {
			return err
		}
		l.in.Prelude = append(l.in.Prelude, l.parse("std/"+p, src))
		return nil
	})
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
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".alloy") {
			return err
		}
		dir := path.Dir(p)
		if dir == "prelude" || disk[dir] {
			return nil
		}
		if !target.Source(p, l.tgt, false) {
			if l.tgt != nil && !target.IsTest(p) && (needed == nil || needed[dir]) {
				if c, _ := target.ConstraintOf(p); !c.Matches(*l.tgt) {
					if src, err := fs.ReadFile(std.FS, p); err == nil {
						var td diag.List
						l.noteOther(dir, parser.ParseFile("std/"+p, src, &td), c.Label())
					}
				}
			}
			return nil
		}
		if needed != nil && !needed[dir] {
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
func stdNames(t *target.Target) map[string]bool {
	names := map[string]bool{}
	_ = fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && target.Source(p, t, false) {
			if dir := path.Dir(p); dir != "prelude" {
				names[dir] = true
			}
		}
		return nil
	})
	return names
}

// stdImportPathOfDir reports the std import path of a directory inside a
// std tree: some "std" path segment followed by a suffix that is a std
// package (std/strconv gives strconv, std/encoding/json gives
// encoding/json). It scans segments of the cleaned path, then of the
// absolute path, so relative, ./-prefixed, trailing-slash and "." forms
// all classify the same way. The last matching segment wins.
func stdImportPathOfDir(dir string, names map[string]bool) (string, bool) {
	clean := filepath.Clean(dir)
	candidates := []string{clean}
	if abs, err := filepath.Abs(clean); err == nil && abs != clean {
		candidates = append(candidates, abs)
	}
	for _, c := range candidates {
		segs := strings.Split(c, string(filepath.Separator))
		for i := len(segs) - 1; i >= 0; i-- {
			if segs[i] != "std" || i+1 >= len(segs) {
				continue
			}
			imp := strings.Join(segs[i+1:], "/")
			if names[imp] {
				return imp, true
			}
		}
	}
	return "", false
}

// resolveStdImport reports the std import path for files declaring
// package pkg in directory dir. The declared package owns identity
// and privilege; the path only keys the import path. First choice is
// the std tree the directory sits in, when that import path's last
// segment is pkg. Second choice is the unique std package whose last
// segment is pkg, wherever the directory lives.
func (l *loader) resolveStdImport(dir, pkg string) (string, bool) {
	if imp, ok := stdImportPathOfDir(dir, l.in.StdNames); ok && path.Base(imp) == pkg {
		return imp, true
	}
	found := ""
	count := 0
	for imp := range l.in.StdNames {
		if path.Base(imp) == pkg {
			found, count = imp, count+1
		}
	}
	if count == 1 {
		return found, true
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
func (l *loader) partitionStdSiblings(dir string, files []*ast.File) []*ast.File {
	pkg := ""
	for _, f := range files {
		if f == nil || f.Package == "" || f.Package == "main" {
			continue
		}
		if pkg == "" {
			pkg = f.Package
		} else if pkg != f.Package {
			return files // more than one other package: leave merged
		}
	}
	if pkg == "" {
		return files
	}
	imp, ok := l.resolveStdImport(dir, pkg)
	if !ok {
		return files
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
	return kept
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
// It scans std sources for imports instead of parsing them. Any file
// whose imports cannot be scanned makes it return nil (parse all).
func (l *loader) neededStd() map[string]bool {
	imports := map[string][]string{}
	err := fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !target.Source(p, l.tgt, false) {
			return err
		}
		if path.Dir(p) == "prelude" {
			return nil
		}
		src, err := fs.ReadFile(std.FS, p)
		if err != nil {
			return err
		}
		paths, ok := scanImports(src)
		if !ok {
			return errScanImports
		}
		imports[path.Dir(p)] = append(imports[path.Dir(p)], paths...)
		return nil
	})
	if err != nil {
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

// dirFiles parses the package in a directory that belongs to the
// loader's target. A file left out for another target has its names
// recorded in other, under key.
func (l *loader) dirFiles(dir string, withTests bool, key string) ([]*ast.File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".alloy") {
			continue
		}
		name := filepath.Join(dir, e.Name())
		if !target.Source(e.Name(), l.tgt, withTests) {
			if l.tgt != nil && (withTests || !target.IsTest(e.Name())) {
				if c, _ := target.ConstraintOf(e.Name()); !c.Matches(*l.tgt) {
					if src, err := os.ReadFile(name); err == nil {
						var td diag.List
						l.noteOther(key, parser.ParseFile(name, src, &td), c.Label())
					}
				}
			}
			continue
		}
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
		if main, err = l.dirFiles(input, l.tests, ""); err != nil {
			return err
		}
		if l.tests {
			// Files declaring a std package load from disk at std
			// privilege; package main files stay as user code.
			main = l.partitionStdSiblings(input, main)
		}
		if len(main) == 0 && l.stdImp == "" {
			if l.tgt != nil {
				if labs := labelsFor(l.other, ""); len(labs) > 0 {
					return fmt.Errorf("%s: no .alloy files for %s; the files here are for %s", input, l.tgt.String(), strings.Join(labs, ", "))
				}
			}
			return fmt.Errorf("%s: no .alloy files", input)
		}
	} else {
		if !strings.HasSuffix(input, ".alloy") {
			return fmt.Errorf("%s: not a .alloy file or a directory", input)
		}
		if target.IsTest(input) && !l.tests {
			return fmt.Errorf("%s is a _test.alloy file, which builds leave out: name its directory, or use alloyc test", input)
		}
		src, err := os.ReadFile(input)
		if err != nil {
			return err
		}
		root = filepath.Dir(input)
		main = []*ast.File{l.parse(input, src)}
		// A sibling left out for another target may be where a name
		// this file uses is declared; record it so the error can say so.
		if l.tgt != nil {
			if entries, err := os.ReadDir(root); err == nil {
				for _, e := range entries {
					name := e.Name()
					if e.IsDir() || name == filepath.Base(input) || !strings.HasSuffix(name, ".alloy") {
						continue
					}
					if !target.Source(name, l.tgt, false) && !target.IsTest(name) {
						if c, _ := target.ConstraintOf(name); !c.Matches(*l.tgt) {
							if b, err := os.ReadFile(filepath.Join(root, name)); err == nil {
								var td diag.List
								l.noteOther("", parser.ParseFile(filepath.Join(root, name), b, &td), c.Label())
							}
						}
					}
				}
			}
		}
	}
	l.in.User[""] = main
	project, err := mod.Load(root)
	if err != nil {
		return err
	}
	if project != nil {
		var failed error
		_, err := loadModules(project, &l.in, root, l.other, func(dir, key string) []*ast.File {
			files, err := l.dirFiles(dir, false, key)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = err
			}
			return files
		})
		return cmp.Or(failed, err)
	}
	// Every relative import is recorded in Imports, by its site, so
	// the checker resolves it through Key (or the Err of a package
	// whose files are all for another target) instead of falling
	// back to a path that only matches at the top level.
	l.in.Imports = map[check.Import]check.Imported{}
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
				site := check.Import{From: from, Path: im.Path}
				if _, ok := l.in.User[key]; ok {
					if key != "" {
						l.in.Imports[site] = check.Imported{Key: key}
					}
					continue
				}
				files, err := l.dirFiles(filepath.Join(root, filepath.FromSlash(key)), false, key)
				if err != nil || len(files) == 0 {
					if err == nil && len(files) == 0 {
						if labs := labelsFor(l.other, key); len(labs) > 0 {
							l.in.Imports[site] = check.Imported{Err: fmt.Sprintf("package %q not found: its files are for %s only (this build is for %s)", im.Path, strings.Join(labs, ", "), inputTargetLabel(&l.in))}
						}
					}
					continue // the checker reports the import
				}
				l.in.User[key] = files
				queue = append(queue, key)
				l.in.Imports[site] = check.Imported{Key: key}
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
	var tgt target.Target
	if o.Target != "" {
		parsed, err := target.Parse(o.Target, target.Host())
		if err != nil {
			return nil, err
		}
		tgt = parsed
		if upTo == stageAll {
			if probed, err := probeClangTarget(*o); err == nil {
				if err := targetMismatch(*o, parsed, probed); err != nil {
					return nil, err
				}
			}
		}
	} else if upTo == stageAll {
		tgt, _ = ResolveTarget("")
	} else {
		tgt = target.Host()
	}
	l := &loader{in: check.Input{Std: map[string][]*ast.File{}, StdNames: stdNames(&tgt), User: map[string][]*ast.File{}, TargetOS: tgt.OS, TargetArch: tgt.Arch}, tests: o.tests, tgt: &tgt, other: map[string]string{}}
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
	l.in.Other = l.other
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

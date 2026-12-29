package driver

import (
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/mod"
	"github.com/anicoll/alloy/std"
	"github.com/anicoll/alloy/target"
)

// loadModules loads the packages of a program that has an alloy.mod: those the
// main package imports, those they import, and so on. A package's key is its
// full import path. root is the main package's directory, as file names are to
// be written, and read parses the package in a directory. It returns the
// directories of the packages imported by their full path.
func loadModules(p *mod.Project, in *check.Input, root string, other map[string]string, read func(dir, key string) []*ast.File) (map[importSite]string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	in.Imports, in.Prefixes, in.Dependencies = map[check.Import]check.Imported{}, map[string]string{}, map[string]bool{}
	in.Modules, in.Allow = map[string]string{}, map[string][]string{}
	for _, a := range p.Main.File.Allow {
		in.Allow[a.Path] = a.Services
	}
	in.AllowC, in.Link = map[string]bool{}, map[string][]string{"": p.Main.File.Link}
	for _, a := range p.Main.File.AllowC {
		in.AllowC[a.Path] = true
	}
	type pkg struct {
		dir    string // absolute
		module *mod.Module
	}
	pkgs := map[string]pkg{"": {abs, p.Main}} // the nearest alloy.mod is the main one
	dirs := map[importSite]string{}
	queue := []string{""}
	for i := 0; i < len(queue); i++ {
		from := queue[i]
		for _, f := range in.User[from] {
			if f == nil {
				continue
			}
			for _, im := range f.Imports {
				if !strings.HasPrefix(im.Path, ".") && !mod.IsModuleImport(im.Path) {
					continue
				}
				site := check.Import{From: from, Path: im.Path}
				if _, done := in.Imports[site]; done {
					continue
				}
				t, why := p.Resolve(pkgs[from].module, pkgs[from].dir, im.Path)
				if why != nil {
					in.Imports[site] = check.Imported{Err: why.Msg, Help: why.Help}
					continue
				}
				if t.Dir == abs {
					in.Imports[site] = check.Imported{Err: "package \"" + im.Path + "\" is the main package, which can't be imported"}
					continue
				}
				if _, ok := in.User[t.Path]; !ok {
					name := t.Dir
					if t.Module == p.Main {
						if rel, err := filepath.Rel(abs, t.Dir); err == nil {
							name = filepath.Join(root, rel)
						}
					}
					files := read(name, t.Path)
					switch {
					case len(files) == 0:
						if labs := labelsFor(other, t.Path); len(labs) > 0 {
							in.Imports[site] = check.Imported{Err: fmt.Sprintf("package %q not found: its files are for %s only (this build is for %s)", im.Path, strings.Join(labs, ", "), inputTargetLabel(in))}
						} else {
							in.Imports[site] = check.Imported{Err: "package \"" + im.Path + "\" not found: there are no .alloy files in " + name}
						}
						continue
					case slices.ContainsFunc(files, func(f *ast.File) bool { return f != nil && f.Package == "main" }):
						in.Imports[site] = check.Imported{Err: "package \"" + im.Path + "\" is package main, which can't be imported"}
						continue
					}
					in.User[t.Path], pkgs[t.Path] = files, pkg{t.Dir, t.Module}
					if in.Dependencies[t.Path] = t.Module != p.Main; t.Module != p.Main {
						in.Modules[t.Path] = t.Module.Path
						in.Link[t.Module.Path] = t.Module.File.Link
					}
					queue = append(queue, t.Path)
				}
				in.Imports[site] = check.Imported{Key: t.Path}
				if mod.IsModuleImport(im.Path) {
					dirs[importSite{pkgs[from].dir, im.Path}] = pkgs[t.Path].dir
				}
			}
		}
	}
	prefixes(in, queue[1:])
	return dirs, nil
}

type importSite struct{ dir, path string }

// inputTargetLabel is "os/arch" from in, with host parts filled in.
func inputTargetLabel(in *check.Input) string {
	t := target.Host()
	if in.TargetOS != "" {
		t.OS = in.TargetOS
	}
	if in.TargetArch != "" {
		t.Arch = in.TargetArch
	}
	return t.String()
}

// prefixes names the symbols and types of each package after it, or after its
// whole path in quotes when the name alone could be taken for another's: two
// packages with one name, or a std package whose path begins with it ("text."
// and a type tabwriter would be text/tabwriter's). No name or path has a quote.
func prefixes(in *check.Input, keys []string) {
	names := map[string]string{}
	count := map[string]int{"main": 1, "fmt": 1}
	// The prelude's types have no prefix: "Atomic.load" is a method.
	for _, f := range in.Prelude {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.TypeDecl:
				count[d.Name] = 1
			case *ast.FuncDecl:
				if d.Recv != nil {
					if t, ok := d.Recv.Type.(*ast.NamedType); ok {
						count[t.Name] = 1
					}
				}
			}
		}
	}
	// What std offers, from the tree itself: only the packages a
	// program imports are parsed by then, but a name clash with any
	// of them still needs disambiguating.
	var tgt *target.Target
	if in.TargetOS != "" || in.TargetArch != "" {
		t := target.Host()
		if in.TargetOS != "" {
			t.OS = in.TargetOS
		}
		if in.TargetArch != "" {
			t.Arch = in.TargetArch
		}
		tgt = &t
	}
	seen := map[string]bool{}
	_ = fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && target.Source(p, tgt, false) && path.Dir(p) != "prelude" && !seen[path.Dir(p)] {
			seen[path.Dir(p)] = true
			first, _, _ := strings.Cut(path.Dir(p), "/")
			count[first]++
		}
		return nil
	})
	for _, k := range keys {
		name := path.Base(k)
		if files := in.User[k]; len(files) > 0 && files[0] != nil && files[0].Package != "" {
			name = files[0].Package
		}
		names[k] = name
		count[name]++
	}
	for _, k := range keys {
		name := names[k]
		if count[name] > 1 {
			name = `"` + k + `"`
		}
		in.Prefixes[k] = name + "."
	}
}

// importErrors says on the program's own import lines that there are errors in
// a dependency, where an editor shows them: in is what loadModules filled in.
func importErrors(in *check.Input, diags []diag.Diag) []diag.Diag {
	of := map[string]string{} // a dependency's files -> its package
	for key, files := range in.User {
		for _, f := range files {
			if in.Dependencies[key] && f != nil {
				of[f.Path] = key
			}
		}
	}
	var leads func(from, to string, seen map[string]bool) bool
	leads = func(from, to string, seen map[string]bool) bool {
		if from == to {
			return true
		}
		seen[from] = true
		for _, f := range in.User[from] {
			for _, im := range f.Imports {
				next := in.Imports[check.Import{From: from, Path: im.Path}].Key
				if next != "" && !seen[next] && leads(next, to, seen) {
					return true
				}
			}
		}
		return false
	}
	var out []diag.Diag
	for _, d := range diags {
		bad, ok := of[d.Pos.File]
		if !ok {
			continue
		}
		for _, from := range slices.Sorted(maps.Keys(in.User)) {
			if in.Dependencies[from] {
				continue
			}
			for _, f := range in.User[from] {
				for _, im := range f.Imports {
					to := in.Imports[check.Import{From: from, Path: im.Path}].Key
					if to != "" && in.Dependencies[to] && leads(to, bad, map[string]bool{}) {
						out = append(out, diag.Diag{Pos: im.Pos, Msg: fmt.Sprintf("in %s: %s (%s)", bad, d.Msg, d.Pos), Help: d.Help})
					}
				}
			}
		}
	}
	return out
}

package driver

import (
	"cmp"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/mod"
	"github.com/anicoll/alloy/service"
)

// ReportUses says what a module that has just been required uses of the system
// and alloy.mod doesn't allow yet, and so for the modules that it needs. It
// looks at all packages of the module, as the program imports none of them yet.
// Nothing of them is run.
func ReportUses(dir, module string, w io.Writer) error {
	p, err := mod.Load(dir)
	if err != nil || p == nil || p.Modules[module] == nil {
		return err
	}
	l := &loader{in: check.Input{Std: map[string][]*ast.File{}, StdNames: stdNames(), User: map[string][]*ast.File{}, Uses: new([]check.Use), C: new([]check.CUse)}}
	if err := l.embeddedPrelude(); err != nil {
		return err
	}
	if err := l.embedded(nil); err != nil {
		return err
	}
	packages, broken, err := l.packages(p.Modules[module])
	if err != nil {
		return err
	}
	main := "package main\n\nimport (\n"
	for i, imp := range packages {
		main += fmt.Sprintf("\tp%d %q\n", i, imp)
	}
	l.in.User[""] = []*ast.File{l.parse("main.alloy", []byte(main+")\n\nfunc main() {}\n"))}
	var failed error
	_, err = loadModules(p, &l.in, p.Root, func(dir string) []*ast.File {
		files, err := l.dirFiles(dir, false)
		if err != nil {
			failed = err
		}
		return files
	})
	if err != nil || failed != nil {
		return cmp.Or(failed, err)
	}
	// Errors, among them that nothing here uses the imports, are for the build.
	func() {
		defer func() {
			// The checker is made for programs without syntax errors.
			if r := recover(); r != nil {
				l.d.Errorf(ast.Pos{File: module}, "%v", r)
			}
		}()
		check.Check(&l.in, &l.d)
	}()
	bad := broken || slices.ContainsFunc(l.d.Diags, func(d diag.Diag) bool { return d.Pos.File != "main.alloy" })

	uses := *l.in.Uses
	var lines []string
	for i := 0; i < len(uses); {
		m, allow := uses[i].Module, slices.Clone(l.in.Allow[uses[i].Module])
		n := len(allow)
		for ; i < len(uses) && uses[i].Module == m; i++ {
			if !slices.Contains(l.in.Allow[m], uses[i].Service) {
				allow = append(allow, uses[i].Service)
				fmt.Fprintf(w, "alloyc: %s uses %s\n", m, uses[i])
			}
		}
		if len(allow) > n {
			lines = append(lines, "\t"+service.AllowLine(m, allow)+"\n")
		}
	}
	if len(lines) > 0 {
		fmt.Fprintf(w, "alloyc: a build is refused unless %s allows what the packages in it use. For all of the above, if you trust them with it:\n%s", mod.FileName, strings.Join(lines, ""))
	}
	for _, u := range *l.in.C {
		if !l.in.AllowC[u.Module] {
			fmt.Fprintf(w, "alloyc: %s calls C. %s\n    %s\n", u.Module, check.CWarning, strings.Join(u.Lines(), "\n    "))
			fmt.Fprintf(w, "alloyc: a build is refused without this line in %s. It is not part of the above: add it only if you trust the module with everything:\n\t%s\n", mod.FileName, u.AllowLine())
		}
	}
	if bad {
		fmt.Fprintf(w, "alloyc: %s has errors, so it may use more than was found\n", module)
	}
	return nil
}

// packages lists the import paths of the packages of a module, programs and
// tests left out, and says whether it left out some with syntax errors.
func (l *loader) packages(m *mod.Module) (out []string, broken bool, err error) {
	err = filepath.WalkDir(m.Dir, func(name string, e fs.DirEntry, err error) error {
		if err != nil || !e.IsDir() {
			return err
		}
		if name != m.Dir && (strings.HasPrefix(e.Name(), ".") || e.Name() == "testdata" || mod.IsRoot(name)) {
			return filepath.SkipDir
		}
		var try loader
		files, err := try.dirFiles(name, false)
		if err != nil || len(files) == 0 {
			return err
		}
		if try.d.HasErrors() {
			broken = true
			return nil
		}
		if slices.ContainsFunc(files, func(f *ast.File) bool { return f.Package == "main" }) {
			return nil
		}
		rel, err := filepath.Rel(m.Dir, name)
		if err != nil {
			return err
		}
		if imp := path.Join(m.Path, filepath.ToSlash(rel)); mod.CheckImportPath(imp) == nil {
			out = append(out, imp)
		}
		return nil
	})
	return out, broken, err
}

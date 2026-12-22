package reuse

import (
	"go/ast"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/allocid"
)

// lineDirectiveReason declines a file whose positions are not its own. Every
// analysis names an allocation by file, line and column. A //line directive
// lets the source choose them, so an allocation without a plan can carry the
// position, and with it the plan, of another one.
const lineDirectiveReason = "line_directive: a //line or /*line*/ directive gives this file, or a position in it, to other source, so a plan may be about another allocation"

// borrowedFiles returns the files with a line directive and the files that a
// directive names. The scan is by comment, so a directive that the compiler
// would ignore counts as well.
func borrowedFiles(pkgs []*packages.Package) map[string]bool {
	out := map[string]bool{}
	seen := map[*packages.Package]bool{}
	var visit func(p *packages.Package)
	visit = func(p *packages.Package) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		for _, f := range p.Syntax {
			markBorrowed(p, f, out)
		}
		for _, imp := range p.Imports {
			visit(imp)
		}
	}
	for _, p := range pkgs {
		visit(p)
	}
	return out
}

func markBorrowed(p *packages.Package, f *ast.File, out map[string]bool) {
	path := ""
	for _, g := range f.Comments {
		for _, c := range g.List {
			rest, ok := strings.CutPrefix(c.Text, "//line ")
			if !ok {
				if rest, ok = strings.CutPrefix(c.Text, "/*line "); !ok {
					continue
				}
				rest = strings.TrimSuffix(rest, "*/")
			}
			if path == "" {
				path = p.Fset.PositionFor(f.FileStart, false).Filename
				out[allocid.NormalizeFile(path)] = true
			}
			// "name:line" or "name:line:column". The name may contain colons,
			// so both readings count.
			for range 2 {
				i := strings.LastIndex(rest, ":")
				if i < 0 {
					break
				}
				rest = strings.TrimSpace(rest[:i])
				if rest == "" {
					break // this file
				}
				name := rest
				if !filepath.IsAbs(name) {
					name = filepath.Join(filepath.Dir(path), name)
				}
				out[allocid.NormalizeFile(name)] = true
			}
		}
	}
}

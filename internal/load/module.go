package load

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// module is the listing that UnloadedUser reads, made on first use.
type module struct {
	listed bool
	pkgs   []*packages.Package
	err    error
}

// list loads the names and imports of every package of the main module, or of
// every module of the workspace, as it is built and as go test builds it.
func (m *module) list(opts Options) ([]*packages.Package, error) {
	if !m.listed {
		m.listed = true
		m.pkgs, m.err = packages.Load(&packages.Config{
			Mode:       packages.NeedName | packages.NeedImports | packages.NeedDeps | packages.NeedForTest,
			Dir:        opts.Dir,
			BuildFlags: opts.BuildFlags,
			Tests:      true,
		}, "work")
	}
	return m.pkgs, m.err
}

// UnloadedUser returns a package of the main module, or one that such a package
// needs, that uses the package path and is not a root of p; "" if every user
// is a root. A rewritten library is built into every program of its module and
// into its tests, so what holds for the loaded programs alone does not decide.
//
// Files that the build tags leave out are not seen, and neither are other
// modules that use this one. It is an error if path is not in the module.
func (p *Program) UnloadedUser(path string) (string, error) {
	pkgs, err := p.module.list(p.Options)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(pkgs, func(q *packages.Package) bool { return q.PkgPath == path }) {
		return "", fmt.Errorf("%s is not in the main module", path)
	}
	return p.UserAmong(pkgs, path, nil), nil
}

// UserAmong is UnloadedUser for the packages that pkgs import or are. It calls
// user, if not nil, for each of pkgs that uses path, directly or not. The test
// files of a root count as loaded: whether they were is for the caller to ask.
func (p *Program) UserAmong(pkgs []*packages.Package, path string, user func(*packages.Package)) string {
	roots := map[string]bool{}
	for _, r := range p.Packages {
		roots[r.PkgPath] = true
	}
	missing := ""
	uses, seen := map[*packages.Package]bool{}, map[*packages.Package]bool{}
	var walk func(q *packages.Package) bool
	walk = func(q *packages.Package) bool {
		if seen[q] {
			return uses[q]
		}
		seen[q] = true
		uses[q] = q.PkgPath == path
		for _, imp := range q.Imports {
			uses[q] = walk(imp) || uses[q]
		}
		of := q.PkgPath
		if q.ForTest != "" && of == q.ForTest+"_test" {
			of = q.ForTest
		} else if q.Name == "main" {
			of = strings.TrimSuffix(of, ".test") // the program go test makes
		}
		if uses[q] && !roots[of] && (missing == "" || of < missing) {
			missing = of
		}
		return uses[q]
	}
	for _, q := range pkgs {
		if walk(q) && user != nil {
			user(q)
		}
	}
	return missing
}

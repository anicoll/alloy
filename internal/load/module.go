package load

import (
	"fmt"

	"golang.org/x/tools/go/packages"
)

// ListModule lists every package of the main module, or of every module of the
// workspace, as it is built and as go test builds it, with all they import.
// The packages have names and imports only. It answers who can use a package,
// whatever was loaded for analysis.
func ListModule(opts Options) ([]*packages.Package, error) {
	pkgs, err := packages.Load(&packages.Config{
		Mode:       packages.NeedName | packages.NeedImports | packages.NeedDeps | packages.NeedForTest,
		Dir:        opts.Dir,
		BuildFlags: opts.BuildFlags,
		Tests:      true,
	}, "work")
	if err != nil {
		return nil, err
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("the module of %q has no packages", opts.Dir)
	}
	return pkgs, nil
}

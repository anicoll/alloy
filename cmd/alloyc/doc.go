package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/doc"
	"github.com/anicoll/alloy/mod"
)

// docCommand is "alloyc doc [package[.Symbol] | dir [Symbol]]".
func docCommand(args []string) int {
	if len(args) == 0 {
		fmt.Println("standard packages: " + strings.Join(doc.StdPackages(), " "))
		fmt.Println("alloyc doc <package>[.<symbol>] or alloyc doc <directory> [symbol]")
		return 0
	}
	what, symbol := args[0], ""
	if len(args) > 1 {
		symbol = args[1]
	}
	var p *doc.Package
	var err error
	// A "/" as well as the dot: strings.Fields and Option.map are not paths.
	if strings.Contains(what, "/") && mod.IsModuleImport(what) {
		if st, statErr := os.Stat(what); statErr != nil || !st.IsDir() {
			p, symbol, err = modulePackage(what, symbol)
		} else {
			p, err = doc.Dir(what)
		}
	} else if st, statErr := os.Stat(what); statErr == nil && st.IsDir() && !slices.Contains(doc.StdPackages(), what) {
		p, err = doc.Dir(what)
	} else {
		if name, sym, ok := strings.Cut(what, "."); ok && symbol == "" {
			what, symbol = name, sym
		}
		switch {
		case slices.Contains(doc.StdPackages(), what):
			p, err = doc.Std(what)
		default:
			// A built-in or prelude name: len, Option, Option.map.
			p, err = doc.Std("prelude")
			symbol = args[0]
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "alloyc:", err)
		return 1
	}
	var found []doc.Symbol
	if symbol != "" {
		if found = p.Lookup(symbol); found == nil {
			fmt.Fprintf(os.Stderr, "alloyc: nothing called %s in package %s\n", symbol, p.Name)
			return 1
		}
	}
	// The comments may be of someone else's module.
	fmt.Print(diag.Escape(p.Text(found)))
	return 0
}

// modulePackage documents a package of the module here or of one it requires,
// named by its import path, with an optional .Symbol after it.
func modulePackage(what, symbol string) (*doc.Package, string, error) {
	project, err := mod.Load(".")
	if err != nil {
		return nil, "", err
	}
	if project == nil {
		return nil, "", fmt.Errorf("no %s here or above, so %s is not known", mod.FileName, what)
	}
	resolve := func(path string) (*doc.Package, error) {
		t, why := project.Resolve(project.Main, project.Root, path)
		if why != nil {
			if why.Help != "" {
				return nil, fmt.Errorf("%s\n%s", why.Msg, why.Help)
			}
			return nil, errors.New(why.Msg)
		}
		return doc.Dir(t.Dir)
	}
	p, err := resolve(what)
	// The last dot may be the one before a symbol: a/b.c is also a path.
	if i := strings.LastIndexByte(what, '.'); err != nil && symbol == "" && i > strings.LastIndexByte(what, '/') {
		if q, e := resolve(what[:i]); e == nil {
			return q, what[i+1:], nil
		}
	}
	return p, symbol, err
}

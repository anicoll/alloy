package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/doc"
	"github.com/anicoll/alloy/driver"
	"github.com/anicoll/alloy/mod"
)

// docCommand is "alloyc doc [package[.Symbol] | dir [Symbol]]".
func docCommand(args []string) int {
	if len(args) == 0 {
		fmt.Println("standard packages: " + strings.Join(doc.StdPackages(), " "))
		fmt.Println("alloyc doc <package>[.<symbol>] or alloyc doc <directory> [symbol]")
		return 0
	}
	if args[0] == "-lends" {
		return lendsCommand(args[1:])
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
	if p.Dir != "" {
		addLends(p) // nothing is said when the package has errors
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

// addLends fills in what the functions of p borrow and keep. It returns the
// names of the generic functions that it can't tell of.
func addLends(p *doc.Package) ([]string, error) {
	lends, err := driver.Lends(p.Dir)
	if err != nil {
		return nil, err
	}
	var unknown []string
	at := map[string][]string{}
	for pos, l := range lends {
		at[fmt.Sprint(filepath.Clean(pos.File), ":", pos.Line)] = l
	}
	for i := range p.Symbols {
		s := &p.Symbols[i]
		l, ok := at[fmt.Sprint(filepath.Clean(s.File), ":", s.Line)]
		if s.Lends = l; !ok && (s.Kind == "func" || s.Kind == "method") {
			unknown = append(unknown, s.Name)
		}
	}
	return unknown, nil
}

// lendsCommand prints what the public functions of a package borrow and keep,
// or how that differs from an earlier listing. A caller can stop compiling when
// it changes, and it isn't in a signature.
func lendsCommand(args []string) int {
	against, dir := "", "."
	if len(args) > 1 && args[0] == "-against" {
		against, args = args[1], args[2:]
	}
	if len(args) > 0 {
		dir = args[0]
	}
	p, err := doc.Dir(dir)
	var unknown []string
	if err == nil {
		unknown, err = addLends(p)
	}
	if errors.Is(err, driver.ErrDiagnostics) {
		err = fmt.Errorf("the package has errors: see alloyc check %s", dir)
	}
	var old []byte
	if err == nil && against != "" {
		old, err = os.ReadFile(against)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "alloyc:", err)
		return 1
	}
	if len(unknown) > 0 {
		fmt.Fprintln(os.Stderr, "alloyc: not listed, as the package doesn't use them itself:", strings.Join(unknown, ", "))
	}
	now := p.Borrowing()
	if against == "" {
		fmt.Print(diag.Escape(now))
		return 0
	}
	lines := func(s string) []string {
		return strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")), "\n")
	}
	was, is := lines(string(old)), lines(now)
	same := true
	for _, l := range was {
		if l != "" && !slices.Contains(is, l) {
			fmt.Println(diag.Escape("- " + l))
			same = false
		}
	}
	for _, l := range is {
		if l != "" && !slices.Contains(was, l) {
			fmt.Println(diag.Escape("+ " + l))
			same = false
		}
	}
	if !same {
		return 1
	}
	return 0
}

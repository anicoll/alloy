package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/anicoll/alloy/check"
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
	if args[0] == "-uses" {
		return usesCommand(args[1:])
	}
	symbol := ""
	if len(args) > 1 {
		symbol = args[1]
	}
	p, symbol, err := findPackage(args[0], symbol)
	if err != nil {
		fmt.Fprintln(os.Stderr, "alloyc:", err)
		return 1
	}
	var unknown, unknownUses []string
	if p.Dir != "" {
		if unknown, _, unknownUses, err = addFacts(p, io.Discard); err != nil {
			fmt.Fprintf(os.Stderr, "alloyc: can't say what the functions borrow; alloyc doc -lends %s says why\n", args[0])
		}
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
	if symbol != "" {
		keep := func(names []string) []string {
			return slices.DeleteFunc(names, func(n string) bool {
				return !slices.ContainsFunc(found, func(s doc.Symbol) bool { return s.Name == n })
			})
		}
		unknown, unknownUses = keep(unknown), keep(unknownUses)
	}
	noteUnknown(unknown)
	noteUnknownUses(unknownUses)
	return 0
}

func noteUnknown(names []string) {
	if len(names) > 0 {
		fmt.Fprintln(os.Stderr, "alloyc: what these borrow isn't known, as the package doesn't use them itself:", strings.Join(names, ", "))
	}
}

func noteUnknownUses(names []string) {
	if len(names) > 0 {
		fmt.Fprintln(os.Stderr, "alloyc: what these use isn't known, as the package doesn't use them itself:", strings.Join(names, ", "))
	}
}

// findPackage finds what "alloyc doc what symbol" is about. The symbol can be
// part of what.
func findPackage(what, symbol string) (*doc.Package, string, error) {
	// A "/" as well as the dot: strings.Fields and Option.map are not paths.
	if strings.Contains(what, "/") && mod.IsModuleImport(what) {
		if st, err := os.Stat(what); err != nil || !st.IsDir() {
			return modulePackage(what, symbol)
		}
		p, err := doc.Dir(what)
		return p, symbol, err
	}
	if st, err := os.Stat(what); err == nil && st.IsDir() && !slices.Contains(doc.StdPackages(), what) {
		p, err := doc.Dir(what)
		return p, symbol, err
	}
	whole := what
	if name, sym, ok := strings.Cut(what, "."); ok && symbol == "" {
		what, symbol = name, sym
	}
	if slices.Contains(doc.StdPackages(), what) {
		p, err := doc.Std(what)
		return p, symbol, err
	}
	// A built-in or prelude name: len, Option, Option.map.
	p, err := doc.Std("prelude")
	return p, whole, err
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

// addFacts fills in what the functions of p borrow and keep, and what they
// were found to use. It returns the names lenders can't tell of, those it can
// for some types, and those with no entry for what they use. What is wrong
// with the package is printed to errs.
func addFacts(p *doc.Package, errs io.Writer) (unknownLends, some, unknownUses []string, err error) {
	lends, uses, err := driver.Document(p.Dir, errs)
	if err != nil {
		return nil, nil, nil, err
	}
	key := func(file string, line, col int) string {
		return fmt.Sprint(filepath.Clean(file), ":", line, ":", col)
	}
	at := map[string]driver.Lent{}
	for pos, l := range lends {
		at[key(pos.File, pos.Line, pos.Col)] = l
	}
	found := map[string]check.FuncUse{}
	for pos, fu := range uses {
		found[key(pos.File, pos.Line, pos.Col)] = fu
	}
	for _, list := range [][]doc.Symbol{p.Symbols, p.Hidden} {
		for i := range list {
			s := &list[i]
			if s.Kind != "func" && s.Kind != "method" {
				continue
			}
			k := key(s.File, s.Line, s.Col)
			l, ok := at[k]
			s.Lends = l.Says
			if !ok {
				unknownLends = append(unknownLends, s.Name)
			} else if l.Some {
				some = append(some, s.Name)
			}
			fu, ok := found[k]
			if !ok {
				unknownUses = append(unknownUses, s.Name)
				continue
			}
			s.Uses, s.Unknown = fu.Services, fu.Unknown
			if len(fu.Via) > 0 {
				s.Via = map[string]string{}
				for svc, chain := range fu.Via {
					s.Via[svc] = strings.Join(chain, " -> ")
				}
			}
		}
	}
	return unknownLends, some, unknownUses, nil
}

const lendsUsage = "usage: alloyc doc -lends [-against file] [dir or import path]"

// lendsCommand prints what the public functions of a package borrow and keep,
// or how that differs from an earlier listing. A caller can stop compiling when
// it changes, and it isn't in a signature.
func lendsCommand(args []string) int {
	against, what := "", ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-against" && i+1 < len(args) && against == "":
			i++
			against = args[i]
		case strings.HasPrefix(a, "-") || what != "":
			fmt.Fprintln(os.Stderr, lendsUsage)
			return 2
		default:
			what = a
		}
	}
	if what == "" {
		what = "."
	}
	p, symbol, err := findPackage(what, "")
	switch {
	case err != nil:
	case symbol != "" || p.Dir == "":
		err = fmt.Errorf("%s is not a directory or the import path of a package of a module", what)
	}
	var unknown, some []string
	if err == nil {
		if unknown, some, _, err = addFacts(p, os.Stderr); errors.Is(err, driver.ErrDiagnostics) {
			return 1
		}
	}
	var old []byte
	if err == nil && against != "" {
		old, err = os.ReadFile(against)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "alloyc:", err)
		return 1
	}
	noteUnknown(unknown)
	if len(some) > 0 {
		fmt.Fprintln(os.Stderr, "alloyc: these are listed for the types that the package uses them with:", strings.Join(some, ", "))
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

const usesUsage = "usage: alloyc doc -uses [-against file] [dir or import path]\n" +
	"What a caller's own String, drop, clone, == or hash does in a generic function is not counted."

var usesChain = regexp.MustCompile(` \(through [^)]*\)`)

func sortLines(s string) string {
	l := strings.SplitAfter(s, "\n")
	slices.Sort(l)
	return strings.Join(l, "")
}

// usesCommand prints what the public functions of a package were found to
// use of the system, or how that differs from an earlier listing.
func usesCommand(args []string) int {
	against, what := "", ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-against" && i+1 < len(args) && against == "":
			i++
			against = args[i]
		case strings.HasPrefix(a, "-") || what != "":
			fmt.Fprintln(os.Stderr, usesUsage)
			return 2
		default:
			what = a
		}
	}
	if what == "" {
		what = "."
	}
	p, symbol, err := findPackage(what, "")
	switch {
	case err != nil:
	case symbol != "" || p.Dir == "":
		err = fmt.Errorf("%s is not a directory or the import path of a package of a module", what)
	}
	var unknownUses []string
	if err == nil {
		if _, _, unknownUses, err = addFacts(p, os.Stderr); errors.Is(err, driver.ErrDiagnostics) {
			return 1
		}
	}
	var old []byte
	if err == nil && against != "" {
		old, err = os.ReadFile(against)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "alloyc:", err)
		return 1
	}
	if len(unknownUses) > 0 {
		fmt.Fprintln(os.Stderr, "alloyc: what these use isn't known, as the package doesn't use them itself:", strings.Join(unknownUses, ", "))
	}
	if !slices.ContainsFunc(slices.Concat(p.Symbols, p.Hidden), func(s doc.Symbol) bool { return s.Kind == "func" || s.Kind == "method" }) {
		fmt.Fprintf(os.Stderr, "alloyc: package %s has no public functions, so there is nothing to list\n", p.Name)
	}
	// A generic function that nothing instantiates has no code to look at. It
	// is listed, so that -against sees one that is new.
	now := p.UsesListing()
	for _, name := range unknownUses {
		now += name + ": not known, as the package doesn't use it\n"
	}
	now = sortLines(now)
	if against == "" {
		fmt.Print(diag.Escape(now))
		return 0
	}
	// A chain may go through private helpers, which can be renamed or moved
	// without a change in what is used.
	lines := func(s string) map[string]string {
		out := map[string]string{}
		for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out[usesChain.ReplaceAllString(l, "")] = l
			}
		}
		return out
	}
	was, is := lines(string(old)), lines(now)
	same := true
	for _, k := range slices.Sorted(maps.Keys(was)) {
		if _, ok := is[k]; !ok {
			fmt.Println(diag.Escape("- " + was[k]))
			same = false
		}
	}
	for _, k := range slices.Sorted(maps.Keys(is)) {
		if _, ok := was[k]; !ok {
			fmt.Println(diag.Escape("+ " + is[k]))
			same = false
		}
	}
	if !same {
		return 1
	}
	return 0
}

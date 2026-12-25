package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/anicoll/alloy/lang/doc"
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
	if st, statErr := os.Stat(what); statErr == nil && st.IsDir() && !slices.Contains(doc.StdPackages(), what) {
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
	fmt.Print(p.Text(found))
	return 0
}

package main

import (
	"flag"
	"fmt"
	"github.com/anicoll/alloy/internal/load"
	"os"
	"strings"

	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/publish"
)

// runAttribute implements `golife attribute`: group an allocation profile
// by class, module, package, function and source location.
func runAttribute(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("attribute", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	profilePath := fs.String("profile", "", "allocation (pprof) profile to attribute (required)")
	by := fs.String("by", "", "comma-separated dimensions: class,module,package,function,location (default: all)")
	top := fs.Int("top", 10, "rows per dimension; the rest are folded into an \"other\" row (0 = all)")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to resolve packages from (default: working directory)")
	noResolve := fs.Bool("no-resolve", false, "skip module resolution (path heuristics only; dependencies report as unresolved)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *profilePath == "" || (*format != "text" && *format != "json") {
		fmt.Fprintln(stderr, "usage: golife attribute -profile=mem.prof [-by=...] [-top=N] [-format=text|json] [patterns...]")
		return 2
	}
	opts := attribution.Options{Top: *top}
	if *by != "" {
		opts.GroupBy = strings.Split(*by, ",")
	}
	if !*noResolve {
		var flags []string
		if *tags != "" {
			flags = []string{"-tags=" + *tags}
		}
		r, err := attribution.LoadResolver(*dir, fs.Args(), flags)
		if err != nil {
			fmt.Fprintf(stderr, "golife attribute: %v (use -no-resolve to skip module resolution)\n", err)
			return 1
		}
		opts.Resolver = r
	}
	rep, err := attribution.Build(*profilePath, opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife attribute: %v\n", err)
		return 1
	}
	if *format == "json" {
		if err := publish.JSON(stdout, rep, load.ModuleRoot(*dir), *profilePath); err != nil {
			fmt.Fprintf(stderr, "golife attribute: %v\n", err)
			return 1
		}
		return 0
	}
	attribution.WriteText(stdout, rep)
	return 0
}

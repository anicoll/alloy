package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/depclass"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
)

// runDepReport implements `golife depreport`: practical analysis coverage
// of a workload across its dependency graph (issue #45 §7, §9).
func runDepReport(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("depreport", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	profilePath := fs.String("profile", "", "allocation (pprof) profile of the workload (required)")
	escapePath := fs.String("escape", "", "compiler escape diagnostics file, or \"auto\"")
	top := fs.Int("top", 10, "heaviest sites to list")
	sf := bindScopeFlags(fs, string(load.ScopeDependencies))
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *profilePath == "" || (*format != "text" && *format != "json") {
		fmt.Fprintln(stderr, "usage: golife depreport -profile=mem.prof [-scope=dependencies|all|application] [-include=...] [-format=text|json] [patterns...]")
		return 2
	}
	patterns := fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	opts := load.Options{Patterns: patterns, Dir: *dir, Dependencies: true}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife depreport: %v\n", err)
		return 1
	}
	if err := sf.apply(prog, *dir, patterns, opts.BuildFlags, *profilePath); err != nil {
		fmt.Fprintf(stderr, "golife depreport: %v\n", err)
		return 2
	}
	resolver, err := attribution.LoadResolver(*dir, patterns, opts.BuildFlags)
	if err != nil {
		fmt.Fprintf(stderr, "golife depreport: %v\n", err)
		return 1
	}
	attr, err := attribution.Build(*profilePath, attribution.Options{Resolver: resolver, GroupBy: []string{attribution.ByClass}})
	if err != nil {
		fmt.Fprintf(stderr, "golife depreport: %v\n", err)
		return 1
	}
	// One shared context for coverage and the dependency classes.
	ctx := analysis.Build(prog)
	cov, err := coverage.BuildWithOptionsCtx(ctx, toolVersion, coverage.Options{ProfilePath: *profilePath, EscapePath: *escapePath})
	if err != nil {
		fmt.Fprintf(stderr, "golife depreport: %v\n", err)
		return 1
	}
	rep := depclass.BuildReport(attr, cov, depclass.Classify(ctx.Graph, ctx.Summaries), *top)
	if *format == "json" {
		if err := publish.JSON(stdout, struct {
			*depclass.Report
			Scope *load.ScopeResult `json:"scope"`
		}{rep, prog.ScopeResult}, prog.ModuleRoot(), *profilePath); err != nil {
			fmt.Fprintf(stderr, "golife depreport: %v\n", err)
			return 1
		}
		return 0
	}
	depclass.WriteText(stdout, rep)
	writeScope(stdout, prog.ScopeResult)
	return 0
}

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// runSummaries implements `golife summaries`: the reusable function-effect
// summaries for every function inside the analysis scope.
func runSummaries(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("summaries", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	profilePath := fs.String("profile", "", "allocation profile, used by -top-allocation-packages")
	only := fs.String("package", "", "only report functions in packages with this import path prefix")
	sf := bindScopeFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife summaries: -format must be text or json, got %q\n", *format)
		return 2
	}
	patterns := fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	opts := load.Options{Patterns: patterns, Dir: *dir, Dependencies: sf.needsDependencies()}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife summaries: %v\n", err)
		return 1
	}
	if err := sf.apply(prog, *dir, patterns, opts.BuildFlags, *profilePath); err != nil {
		fmt.Fprintf(stderr, "golife summaries: %v\n", err)
		return 2
	}
	g := flow.Build(prog)
	reports := effects.Describe(g, effects.ComputeAll(g))
	if *only != "" {
		kept := reports[:0]
		for _, r := range reports {
			if strings.HasPrefix(r.Package, *only) {
				kept = append(kept, r)
			}
		}
		reports = kept
	}
	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(struct {
			Tool      string               `json:"tool"`
			Version   string               `json:"version"`
			Functions []effects.FuncReport `json:"functions"`
			Scope     *load.ScopeResult    `json:"scope"`
		}{"golife summaries", toolVersion, reports, prog.ScopeResult}); err != nil {
			fmt.Fprintf(stderr, "golife summaries: %v\n", err)
			return 1
		}
		return 0
	}
	effects.WriteText(stdout, reports)
	writeScope(stdout, prog.ScopeResult)
	return 0
}

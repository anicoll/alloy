package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anicoll/alloy/internal/analysis"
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
	cacheDir := fs.String("cache", "", "summary cache directory (\"default\" = the user cache dir); summaries are then computed per package, bottom-up")
	sf := bindScopeFlags(fs, "application")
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
	// Exactly one graph build either way. Without a disk cache the
	// shared context builds graph and summaries once; with a cache
	// the graph is built once and summaries come from the per-package
	// cache over that same graph.
	var ctx *analysis.Context
	var sums effects.Summaries
	var stats *effects.CacheStats
	if *cacheDir != "" {
		dir := *cacheDir
		if dir == "default" {
			base, err := os.UserCacheDir()
			if err != nil {
				fmt.Fprintf(stderr, "golife summaries: %v\n", err)
				return 1
			}
			dir = filepath.Join(base, "golife", "summaries")
		}
		g := flow.Build(prog)
		sums, stats, err = effects.ComputeCached(g, effects.CacheConfig{Dir: dir, ToolVersion: toolVersion})
		if err != nil {
			fmt.Fprintf(stderr, "golife summaries: %v\n", err)
			return 1
		}
		ctx = analysis.BuildWithSummaries(prog, g, sums)
	} else {
		ctx = analysis.Build(prog)
	}
	reports := effects.Describe(ctx.Graph, ctx.Summaries)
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
			Cache     *effects.CacheStats  `json:"cache,omitempty"`
		}{"golife summaries", toolVersion, reports, prog.ScopeResult, stats}); err != nil {
			fmt.Fprintf(stderr, "golife summaries: %v\n", err)
			return 1
		}
		return 0
	}
	effects.WriteText(stdout, reports)
	writeScope(stdout, prog.ScopeResult)
	if stats != nil {
		fmt.Fprintf(stdout, "\ncache     %d hit(s), %d miss(es) in %s; analyser memory (runtime Sys) %.1f MiB\n", stats.Hits, stats.Misses, stats.Elapsed().Round(time.Millisecond), float64(stats.PeakSysBytes)/(1<<20))
		for _, e := range stats.Packages {
			if !e.Hit {
				fmt.Fprintf(stdout, "miss      %s (%s)\n", e.Package, e.Reason)
			}
		}
		if stats.Bypassed != "" {
			fmt.Fprintf(stdout, "bypassed  %s\n", stats.Bypassed)
		}
		for _, w := range stats.Widened {
			fmt.Fprintf(stdout, "widened   %s (unknown: resource limit)\n", w)
		}
	}
	return 0
}

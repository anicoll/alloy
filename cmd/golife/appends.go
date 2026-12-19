package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
)

// runAppends implements `golife appends`: ownership-aware append analysis
// (issue #75). It reports backing-storage generations and the strategies
// their facts would permit; it never rewrites code.
func runAppends(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("appends", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	sf := bindScopeFlags(fs, "application")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife appends: -format must be text or json, got %q\n", *format)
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
		fmt.Fprintf(stderr, "golife appends: %v\n", err)
		return 1
	}
	if err := sf.apply(prog, *dir, patterns, opts.BuildFlags, ""); err != nil {
		fmt.Fprintf(stderr, "golife appends: %v\n", err)
		return 2
	}
	rep := appendgen.Analyse(prog, toolVersion)
	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "golife appends: %v\n", err)
			return 1
		}
		return 0
	}
	s := rep.Summary
	fmt.Fprintf(stdout, "golife appends: %d append(s): %d in place, %d replacing, %d may replace; %d in loops, %d loop-carried generation(s)\n",
		s.Appends, s.InPlace, s.Replaces, s.MayReplace, s.InLoop, s.LoopCarriedGens)
	fmt.Fprintf(stdout, "previous generation: %d dead, %d retained, %d escaped; capacity observable: %d\n",
		s.PreviousDead, s.PreviousRetained, s.PreviousEscaped, s.CapObservable)
	fmt.Fprintf(stdout, "eligible (reported only): growth reuse %d, capacity preallocation %d, generation retirement %d\n",
		s.EligibleGrowthReu, s.EligiblePrealloc, s.EligibleRetire)
	for _, x := range rep.Sites {
		fmt.Fprintf(stdout, "\n%s [%s]\n  facts: %v\n  eligible: %v\n", x.Position, x.Class, x.Facts, x.Eligible)
		for _, a := range x.SurvivingAliases {
			fmt.Fprintf(stdout, "  surviving alias: %s %s (%s)\n", a.Kind, a.Value, a.Use)
		}
		for _, b := range x.Blockers {
			fmt.Fprintf(stdout, "  blocked %s: %s\n", b.Strategy, b.Code)
		}
	}
	return 0
}

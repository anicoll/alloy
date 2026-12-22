package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/slotgen"
)

// runSlots implements `golife slots`: ownership of values held in
// persistent container slots (issue #76). It reports roots, stores, readers
// and the strategies their facts would permit; it never rewrites code. It also
// says that the rewrite is switched off.
func runSlots(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("slots", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	sf := bindScopeFlags(fs, "application")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife slots: -format must be text or json, got %q\n", *format)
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
		fmt.Fprintf(stderr, "golife slots: %v\n", err)
		return 1
	}
	if err := sf.apply(prog, *dir, patterns, opts.BuildFlags, ""); err != nil {
		fmt.Fprintf(stderr, "golife slots: %v\n", err)
		return 2
	}
	// The verdicts are the analysis's own, test files included. Whether
	// golife reuse -slots may act on them is another matter: Switch says so.
	rep := slotgen.AnalyseForRewrite(analysis.Build(prog), toolVersion)
	sw := slotgen.CurrentSwitch()
	rep.Switch = &sw
	if *format == "json" {
		if err := publish.JSON(stdout, rep, prog.ModuleRoot()); err != nil {
			fmt.Fprintf(stderr, "golife slots: %v\n", err)
			return 1
		}
		return 0
	}
	s := rep.Summary
	fmt.Fprintf(stdout, "golife slots: %d root(s), %d store(s): %d eligible for per-slot reuse, %d borrowed, %d aliased, %d with a surviving reader, %d eviction(s)\n",
		s.Roots, s.Stores, s.Eligible, s.Borrowed, s.Aliased, s.Surviving, s.Evictions)
	fmt.Fprintf(stdout, "%s\n", sw)
	if sw.State == slotgen.StateDisabled {
		fmt.Fprintln(stdout, "the verdicts below are the analysis's alone; golife reuse and alloy decline every store")
	}
	for _, r := range rep.Roots {
		fmt.Fprintf(stdout, "root %s (%s", r.ID, r.Kind)
		if r.Slots > 0 {
			fmt.Fprintf(stdout, ", %d slots", r.Slots)
		}
		fmt.Fprintf(stdout, "): %d store(s), %d reader(s)\n", r.Stores, len(r.Readers))
	}
	for _, st := range rep.Sites {
		verdict := "BLOCKED "
		if len(st.Eligible) > 0 {
			verdict = "ELIGIBLE"
		}
		fmt.Fprintf(stdout, "%s %s %s %s (%s, value %s)\n", verdict, st.Position, st.Function, st.Op, st.Root, st.Value)
		var codes []string
		for _, b := range st.Blockers {
			codes = append(codes, b.Code)
		}
		if len(codes) > 0 {
			fmt.Fprintf(stdout, "         blocked by: %s\n", strings.Join(codes, ", "))
		}
	}
	return 0
}

package main

import (
	"flag"
	"fmt"
	"github.com/google/pprof/profile"
	"os"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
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
	profilePath := fs.String("profile", "", "allocation profile (pprof, alloc_space): weigh each append site by the bytes its growth allocated")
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
	var weighted *appendgen.Weighted
	if *profilePath != "" {
		f, err := os.Open(*profilePath)
		if err != nil {
			fmt.Fprintf(stderr, "golife appends: %v\n", err)
			return 1
		}
		prof, err := profile.Parse(f)
		f.Close()
		if err != nil {
			fmt.Fprintf(stderr, "golife appends: parse profile: %v\n", err)
			return 1
		}
		weighted = appendgen.Weigh(rep, prof)
	}
	if *format == "json" {
		var out any = rep
		if weighted != nil {
			out = struct {
				*appendgen.Report
				Weighted *appendgen.Weighted `json:"weighted"`
			}{rep, weighted}
		}
		if err := publish.JSON(stdout, out, prog.ModuleRoot(), *profilePath); err != nil {
			fmt.Fprintf(stderr, "golife appends: %v\n", err)
			return 1
		}
		return 0
	}
	s := rep.Summary
	if w := weighted; w != nil {
		pct := func(n int64) float64 {
			if w.TotalBytes == 0 {
				return 0
			}
			return 100 * float64(n) / float64(w.TotalBytes)
		}
		fmt.Fprintf(stdout, "weighted by %s: %d bytes total; %.1f%% allocated by append growth (%d bytes)\n", w.SampleType, w.TotalBytes, pct(w.GrowthBytes), w.GrowthBytes)
		fmt.Fprintf(stdout, "  attributed to an analysed append site: %.1f%% of all bytes; unattributed growth: %.1f%%\n", pct(w.MatchedBytes), pct(w.UnmatchedBytes))
		fmt.Fprintf(stdout, "  at those sites: previous generation dead %.1f%%, retained or escaped %.1f%%; result escapes %.1f%%; capacity observable %.1f%%\n",
			pct(w.PreviousDeadBytes), pct(w.PreviousRetainedByte), pct(w.ResultEscapesBytes), pct(w.CapObservableBytes))
		fmt.Fprintf(stdout, "  eligible (overlapping): growth reuse %.1f%%, capacity preallocation %.1f%%, generation retirement %.1f%%\n",
			pct(w.EligibleBytes[appendgen.GrowthReuse]), pct(w.EligibleBytes[appendgen.CapacityPreallocation]), pct(w.EligibleBytes[appendgen.GenerationRetirement]))
		for _, u := range w.TopUnmatched {
			fmt.Fprintf(stdout, "  unattributed: %d bytes at %s (%s)\n", u.Bytes, u.Position, u.Function)
		}
		fmt.Fprintln(stdout)
	}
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

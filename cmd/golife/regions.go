package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/region"
)

// runRegions implements `golife regions`: aggregate ownership inference
// (issue #46). It reports region plans; it never rewrites code.
func runRegions(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("regions", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	sf := bindScopeFlags(fs, "application")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife regions: -format must be text or json, got %q\n", *format)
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
		fmt.Fprintf(stderr, "golife regions: %v\n", err)
		return 1
	}
	if err := sf.apply(prog, *dir, patterns, opts.BuildFlags, ""); err != nil {
		fmt.Fprintf(stderr, "golife regions: %v\n", err)
		return 2
	}
	rep := region.Analyse(prog, toolVersion)
	if *format == "json" {
		if err := publish.JSON(stdout, rep, prog.ModuleRoot()); err != nil {
			fmt.Fprintf(stderr, "golife regions: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "golife regions: %d region(s): %d eligible, %d conditional, %d declined, %d with static cycles\n",
		rep.Summary.Regions, rep.Summary.Eligible, rep.Summary.Conditional, rep.Summary.Declined, rep.Summary.Cyclic)
	for _, p := range rep.Regions {
		fmt.Fprintf(stdout, "\n%s [%s, %s lifetime]\n", p.ID, p.Kind, p.Lifetime.Scope)
		fmt.Fprintf(stdout, "  roots %d, members %d (%s), borrowed %d, external aliases %d\n", len(p.Roots), len(p.Members), memberSummary(p), len(p.Borrowed)+p.Omitted.Borrowed, len(p.ExternalAliases)+p.Omitted.ExternalAliases)
		pr := p.Properties
		fmt.Fprintf(stdout, "  closure=%s safety=%s retention=%s progress=%s eligibility=%s strategy=%s %s\n",
			pr.OwnershipClosure, pr.LifetimeSafety, pr.BoundedRetention, pr.ReclamationProgress, pr.Eligibility, p.Strategy,
			regionQualifier(pr.Eligibility, pr.OwnershipClosure, pr.LifetimeSafety, pr.BoundedRetention, pr.ReclamationProgress))
		for _, c := range p.Cycles {
			fmt.Fprintf(stdout, "  cycle     %d site(s), runtime topology %v\n", len(c.Sites), c.RuntimeTopology)
		}
		for _, d := range p.Declines {
			line := fmt.Sprintf("  decline   %s/%s: %s", d.Category, d.Code, d.Detail)
			if d.Position != "" {
				line += " @" + d.Position
			}
			fmt.Fprintln(stdout, line)
		}
	}
	return 0
}

func memberSummary(p region.Plan) string {
	pf := 0
	many := 0
	for _, m := range p.Members {
		if m.PointerFree {
			pf++
		}
		if m.Multiplicity == region.MultiplicityMany {
			many++
		}
	}
	return strings.Join([]string{fmt.Sprintf("%d pointer-free", pf), fmt.Sprintf("%d multi-instance", many)}, ", ")
}

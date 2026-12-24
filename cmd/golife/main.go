// Command golife is a standalone analyser for inferred lifetimes in Go.
//
// Usage:
//
//	golife analyse [-format=json|text] [-tags=a,b] [-dir=d] [patterns...]
//	golife attribute -profile=mem.prof [-by=class,module,package,function,location] [-top=N] [-format=json|text] [-dir=d] [patterns...]
//	golife coverage [-format=json|text] [-profile=mem.prof] [-escape=auto|file] [-tags=a,b] [-dir=d] [patterns...]
//	golife run -shadow [-exec] [-format=json|text] [-tags=a,b] [-dir=d] [patterns...]
//	golife reuse [-out dir] [-format=json|text] [-dir=d] [patterns...]
//	golife reclaim [-format=json|text] [-all] [-dir=d] [patterns...]
//	golife version
//
// In analysis mode every unresolved site stays with stock Go: golife
// only reports evidence, it never transforms the analysed program.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
)

const toolVersion = "0.1.0-dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr *os.File) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: golife <analyse|coverage|attribute|summaries|depreport|run -shadow|verify|reuse|reclaim|regions|appends|slots|provenance|version> [options] [patterns...]")
		return 2
	}
	switch args[0] {
	case "version", "-version", "--version":
		fmt.Fprintf(stdout, "golife %s\n", toolVersion)
		return 0
	case "analyse":
		return runAnalyse(args[1:], stdout, stderr)
	case "depreport":
		return runDepReport(args[1:], stdout, stderr)
	case "summaries":
		return runSummaries(args[1:], stdout, stderr)
	case "coverage":
		return runCoverage(args[1:], stdout, stderr)
	case "attribute":
		return runAttribute(args[1:], stdout, stderr)
	case "run":
		return runShadow(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "reuse":
		return runReuse(args[1:], stdout, stderr)
	case "regions":
		return runRegions(args[1:], stdout, stderr)
	case "reclaim":
		return runReclaim(args[1:], stdout, stderr)
	case "slots":
		return runSlots(args[1:], stdout, stderr)
	case "appends":
		return runAppends(args[1:], stdout, stderr)
	case "provenance":
		return runProvenance(args[1:], stdout, stderr)
	case "help", "-help", "--help":
		fmt.Fprintln(stdout, "usage: golife <analyse|coverage|attribute|summaries|depreport|run -shadow|verify|reuse|reclaim|regions|appends|slots|provenance|version> [options] [patterns...]")
		return 0
	default:
		fmt.Fprintf(stderr, "golife: unknown command %q\n", args[0])
		return 2
	}
}

func runAnalyse(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("analyse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	profilePath := fs.String("profile", "", "allocation profile, used by -top-allocation-packages")
	sf := bindScopeFlags(fs, "application")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife analyse: -format must be text or json, got %q\n", *format)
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
		fmt.Fprintf(stderr, "golife analyse: %v\n", err)
		return 1
	}
	if err := sf.apply(prog, *dir, patterns, opts.BuildFlags, *profilePath); err != nil {
		fmt.Fprintf(stderr, "golife analyse: %v\n", err)
		return 2
	}
	rep := lifetime.AnalyseWith(analysis.BuildForReport(prog), toolVersion)
	if *format == "json" {
		var out any = rep
		if sf.active() {
			out = struct {
				*lifetime.Report
				Scope *load.ScopeResult `json:"scope"`
			}{rep, prog.ScopeResult}
		}
		if err := publish.JSON(stdout, out, prog.ModuleRoot()); err != nil {
			fmt.Fprintf(stderr, "golife analyse: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "golife %s  fingerprint %s\n", toolVersion, prog.Fingerprint)
	fmt.Fprintf(stdout, "go %s  %s/%s  patterns %s\n", prog.Build.GoVersion, prog.Build.GOOS, prog.Build.GOARCH, strings.Join(patterns, " "))
	for _, s := range rep.Sites {
		fmt.Fprintf(stdout, "\nsite      %s\n", s.ID)
		fmt.Fprintf(stdout, "object    %s (%s)\n", s.Object, s.Kind)
		fmt.Fprintf(stdout, "properties  lifetime_safety=%s ownership_closure=%s bounded_retention=%s reclamation_progress=%s %s\n",
			s.Properties.LifetimeSafety, s.Properties.OwnershipClosure, s.Properties.BoundedRetention, s.Properties.ReclamationProgress, s.Assurance.Qualifier())
		fmt.Fprintf(stdout, "strategy    %s%s\n", s.Strategy, strategyNote(s.Strategy))
		if s.Verification != "" {
			fmt.Fprintf(stdout, "verification %s: %s\n", s.Verification, s.VerificationDetail)
		}
		if s.ProcessLifetimeRoot {
			fmt.Fprintf(stdout, "retention process-lifetime root: %s\n", s.RetentionRoot)
		} else if s.RetentionRoot != "" {
			fmt.Fprintf(stdout, "retention root: %s\n", s.RetentionRoot)
		}
		if len(s.Path) > 0 {
			fmt.Fprintf(stdout, "path      %s\n", lifetime.RenderPath(s.Path))
		}
		if s.Decision == lifetime.DecisionCandidate && s.Release != nil {
			fmt.Fprintf(stdout, "decision  candidate, unique transfer %s\n", reportOnlyNote)
			fmt.Fprintf(stdout, "release   after %s (%s) in %s", s.Release.After, s.Release.Kind, s.Release.Function)
			if s.Release.Position != "" {
				fmt.Fprintf(stdout, " @%s", s.Release.Position)
			}
			fmt.Fprintf(stdout, " %s\n", reportOnlyNote)
			if len(s.ConditionalOn) > 0 {
				fmt.Fprintf(stdout, "conditional on explicit contract(s): %s\n", strings.Join(s.ConditionalOn, "; "))
			}
			for _, extra := range releasesTail(s) {
				fmt.Fprintf(stdout, "release   after %s (%s) in %s", extra.After, extra.Kind, extra.Function)
				if extra.Position != "" {
					fmt.Fprintf(stdout, " @%s", extra.Position)
				}
				fmt.Fprintf(stdout, " %s\n", reportOnlyNote)
			}
			if len(s.PendingChecks) > 0 {
				fmt.Fprintf(stdout, "pending   %s\n", strings.Join(s.PendingChecks, ", "))
			}
		} else if s.Decision == lifetime.DecisionRegionCandidate {
			fmt.Fprintf(stdout, "decision  region_candidate (bounded loop cohort; no release point yet) %s\n", reportOnlyNote)
			writeConditional(stdout, s)
			for _, r := range s.Reasons {
				fmt.Fprintf(stdout, "reason    %s: %s\n", r.Code, r.Detail)
			}
			if len(s.PendingChecks) > 0 {
				fmt.Fprintf(stdout, "pending   %s\n", strings.Join(s.PendingChecks, ", "))
			}
		} else if s.Decision == lifetime.DecisionIterationCandidate {
			fmt.Fprintf(stdout, "decision  iteration_candidate (loop buffer reuse proposal) %s\n", reportOnlyNote)
			writeConditional(stdout, s)
			if len(s.PendingChecks) > 0 {
				fmt.Fprintf(stdout, "pending   %s\n", strings.Join(s.PendingChecks, ", "))
			}
		} else {
			fmt.Fprintf(stdout, "decision  unknown\n")
			writeConditional(stdout, s)
			for _, r := range s.Reasons {
				line := fmt.Sprintf("reason    %s: %s", r.Code, r.Detail)
				if r.Position != "" {
					line += " @" + r.Position
				}
				fmt.Fprintln(stdout, line)
			}
			if s.EscapePath != "" {
				fmt.Fprintf(stdout, "escape    %s\n", s.EscapePath)
			}
		}
	}
	fmt.Fprintf(stdout, "\nsummary   %d site(s), %d candidate(s), %d region candidate(s), %d unknown\n",
		rep.Summary.Sites, rep.Summary.Candidates, rep.Summary.Regions, rep.Summary.Unknown)
	fmt.Fprintf(stdout, "%s\n", rep.VerificationSummary.Line())
	if rep.ModelCheck != nil {
		writeModelCheck(stdout, rep.ModelCheck)
	}
	if sf.active() {
		writeScope(stdout, prog.ScopeResult)
	}
	return 0
}

func runCoverage(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("coverage", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	profilePath := fs.String("profile", "", "allocation (pprof) profile to attribute to static sites")
	escapePath := fs.String("escape", "", "compiler escape diagnostics file (go build -gcflags=-m output), or \"auto\" to run the compiler")
	metricsPath := fs.String("runtime-metrics", "", "workload runtime totals JSON (alloc_bytes_total, alloc_objects_total) to relate to the profile")
	transform := fs.Bool("transform", false, "classify sites rewritten by `golife reuse` as transformed")
	pipeline := fs.Bool("pipeline", false, "add the allocation-weighted reclamation pipeline (baseline to automatically optimised) and per-category rejections")
	reclamation := fs.Bool("reclamation", false, "add the analysis-only deterministic reclamation feasibility classification (issue #128): lifetime classes, outstanding obligations, ranked blockers and hypothetical strategies; authorises nothing")
	nativePlans := fs.String("native-plans", "", "native plan verification JSON (run -shadow=native -plan=reclaim -format=json); implies -pipeline")
	sf := bindScopeFlags(fs, "application")
	trustIO := fs.Bool("trust-io-contract", false, "with -transform: accept the documented io no-retain contract (see golife reuse)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife coverage: -format must be text or json, got %q\n", *format)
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
		fmt.Fprintf(stderr, "golife coverage: %v\n", err)
		return 1
	}
	if err := sf.apply(prog, *dir, patterns, opts.BuildFlags, *profilePath); err != nil {
		fmt.Fprintf(stderr, "golife coverage: %v\n", err)
		return 2
	}
	rep, err := coverage.BuildWithOptions(prog, toolVersion, coverage.Options{ProfilePath: *profilePath, EscapePath: *escapePath, RuntimeMetricsPath: *metricsPath, Transform: *transform, TrustIOContract: *trustIO, Pipeline: *pipeline, NativePlanPath: *nativePlans, Reclamation: *reclamation})
	if err != nil {
		fmt.Fprintf(stderr, "golife coverage: %v\n", err)
		return 1
	}
	var scopeOut *scopeReport
	if sf.active() {
		var err error
		if scopeOut, err = newScopeReport(prog, sf, *dir, patterns, opts.BuildFlags, *profilePath); err != nil {
			fmt.Fprintf(stderr, "golife coverage: %v\n", err)
			return 1
		}
	}
	if *format == "json" {
		var out any = rep
		if scopeOut != nil {
			out = struct {
				*coverage.Report
				Scope *scopeReport `json:"scope"`
			}{rep, scopeOut}
		}
		if err := publish.JSON(stdout, out, prog.ModuleRoot()); err != nil {
			fmt.Fprintf(stderr, "golife coverage: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintln(stdout, "Alloy — Ownership Coverage")
	fmt.Fprintf(stdout, "Allocation sites                 %d\n", rep.StaticSites)
	fmt.Fprintf(stdout, "Heap allocation sites             %d\n", rep.HeapSites)
	fmt.Fprintf(stdout, "Excluded non-heap sites           %d\n", rep.ExcludedNonHeapSites)
	fmt.Fprintf(stdout, "Build                             %s %s/%s patterns %s\n",
		rep.Build.GoVersion, rep.Build.GOOS, rep.Build.GOARCH, strings.Join(patterns, " "))
	if rep.Profile != nil {
		fmt.Fprintf(stdout, "Profile                           %s (%d samples, %d alloc objects, %d alloc bytes)\n",
			rep.Profile.Path, rep.Profile.Samples, rep.Profile.AllocObjects, rep.Profile.AllocBytes)
		if rep.Profile.SamplingWarning != "" {
			fmt.Fprintf(stdout, "WARNING                           %s\n", rep.Profile.SamplingWarning)
		}
	} else {
		fmt.Fprintln(stdout, "Profile                           none (static site coverage only)")
	}
	if rep.EscapeInfo != nil {
		ei := rep.EscapeInfo
		fmt.Fprintf(stdout, "Escape diagnostics              %s (%d total, %d escapes to heap, %d leaking, %d no-escape, %d inline; %d matched sites, %d ambiguous, %d unmatched)\n",
			ei.Source, ei.Total, ei.Heap, ei.Leaking, ei.NoEscape, ei.Inline, ei.MatchedSites, ei.Ambiguous, ei.Unmatched)
	}
	fmt.Fprintln(stdout, "\nClassification")
	for _, category := range []string{coverage.CategoryStack, coverage.CategoryCandidate, coverage.CategoryChecked, coverage.CategoryRegion, coverage.CategoryTransformed, coverage.CategoryUnknown} {
		fmt.Fprintf(stdout, "%-24s sites=%d objects=%d bytes=%d\n", category,
			rep.SitesByCategory[category], rep.ObjectsByCategory[category], rep.BytesByCategory[category])
	}
	if rep.TransformedConditionalSites > 0 {
		fmt.Fprintf(stdout, "%-24s %d of the transformed sites rely on a trusted assumption (not proof)\n", "", rep.TransformedConditionalSites)
	}
	fmt.Fprintf(stdout, "%-24s objects=%d bytes=%d\n", "ambiguous", rep.AmbiguousObjects, rep.AmbiguousBytes)
	fmt.Fprintf(stdout, "%-24s objects=%d bytes=%d\n", "unmatched", rep.UnmatchedObjects, rep.UnmatchedBytes)
	for _, k := range []string{coverage.UnmatchedCompilerGenerated, coverage.UnmatchedRuntime, coverage.UnmatchedOther} {
		if c, ok := rep.UnmatchedByKind[k]; ok {
			fmt.Fprintf(stdout, "  %-22s objects=%d bytes=%d\n", k, c.Objects, c.Bytes)
		}
	}
	if inv := rep.Implicit; inv != nil && len(inv.Summary)+len(inv.Excluded) > 0 {
		fmt.Fprintln(stdout, "\nImplicit allocations (never eligible; in no category above)")
		for _, s := range inv.Summary {
			fmt.Fprintf(stdout, "%-24s sites=%d heap=%d stack=%d unverified=%d objects=%d bytes=%d\n",
				s.Class, s.Sites, s.Heap, s.Stack, s.Unverified, s.Objects, s.Bytes)
		}
		for _, e := range inv.Excluded {
			fmt.Fprintf(stdout, "  excluded %s: %s (%d)\n", e.Class, e.Reason, e.Count)
		}
	}
	if rep.InlinedBytes > 0 {
		fmt.Fprintf(stdout, "%-24s bytes=%d (matched samples carrying inline frames)\n", "inlined", rep.InlinedBytes)
	}
	if rep.CandidateSiteCoverage != nil {
		fmt.Fprintf(stdout, "\nCandidate coverage              %.1f%% (static sites; includes %d assumption-dependent)\n", *rep.CandidateSiteCoverage*100, rep.CandidateAssumptionDependentSites)
	}
	if rep.DynamicObjectCoverage != nil {
		fmt.Fprintf(stdout, "Dynamic allocation coverage     %.1f%% (objects)\n", *rep.DynamicObjectCoverage*100)
	}
	if rep.AllocatedByteCoverage != nil {
		fmt.Fprintf(stdout, "Allocated-byte coverage         %.1f%% (bytes)\n", *rep.AllocatedByteCoverage*100)
	}
	if rep.CheckedByteCoverage != nil {
		fmt.Fprintf(stdout, "Checked-byte coverage           %.1f%% (bytes)\n", *rep.CheckedByteCoverage*100)
	}
	if rep.TransformedByteCoverage != nil {
		fmt.Fprintf(stdout, "Transformed-byte coverage       %.1f%% (bytes at rewritten sites, not bytes eliminated)\n", *rep.TransformedByteCoverage*100)
	}
	if b := rep.AllocatedByteBounds; b != nil {
		fmt.Fprintf(stdout, "Allocated-byte bounds           [%.1f%%, %.1f%%] (unattributed samples could move it)\n", b.Low*100, b.High*100)
	}
	if r := rep.Runtime; r != nil {
		fmt.Fprintf(stdout, "Runtime totals                  %d bytes, %d objects; profile/runtime bytes %.2f, objects %.2f\n", r.AllocBytes, r.AllocObjects, r.ProfileByteRatio, r.ProfileObjectRatio)
	}
	if pl := rep.Pipeline; pl != nil {
		fmt.Fprintf(stdout, "\nReclamation pipeline (weighted by %s)\n", pl.Weighted)
		for _, st := range pl.Stages {
			fmt.Fprintf(stdout, "%-42s %5.1f%% sites=%d bytes=%d\n", st.Name, st.Share*100, st.Weight.Sites, st.Weight.Bytes)
		}
		fmt.Fprintln(stdout, "Not optimised, by primary reason")
		for _, k := range pl.SortedRejections() {
			w := pl.Rejections[k]
			fmt.Fprintf(stdout, "  %-40s sites=%d bytes=%d\n", k, w.Sites, w.Bytes)
		}
	}
	if rc := rep.Reclamation; rc != nil {
		printReclamation(stdout, rc)
	}
	if len(rep.UnsupportedPatterns) > 0 {
		fmt.Fprintln(stdout, "\nUnsupported patterns by allocated bytes")
		for _, p := range rep.UnsupportedPatterns {
			if p.ByteShare != nil {
				fmt.Fprintf(stdout, "%-32s %6.1f%% bytes=%d sites=%d\n", p.Reason, *p.ByteShare*100, p.Bytes, p.Sites)
			} else {
				fmt.Fprintf(stdout, "%-32s bytes=%d sites=%d\n", p.Reason, p.Bytes, p.Sites)
			}
		}
	}
	if rep.EscapeInfo != nil {
		fmt.Fprintln(stdout, "\nCompiler escape diagnostics by site")
		for _, attr := range rep.SiteAttributions {
			for _, msg := range attr.EscapeDiagnostics {
				fmt.Fprintf(stdout, "%s %s: %s\n", attr.Position, attr.Decision, msg)
			}
		}
	}
	if scopeOut != nil {
		writeScope(stdout, scopeOut.Result)
		if u := scopeOut.Allocation; u != nil && u.Scope != nil {
			fmt.Fprintf(stdout, "unanalysed allocation  %d bytes (%.1f%% of profile) outside the scope; analysed %d bytes; runtime/generated/unresolved %d bytes\n",
				u.Scope.Unanalysed.Bytes, 100*float64(u.Scope.Unanalysed.Bytes)/float64(max(u.Total.Bytes, 1)), u.Scope.Analysed.Bytes, u.Scope.NotSource.Bytes)
		}
	}
	return 0
}

func releasesTail(s lifetime.SiteReport) []lifetime.ReleaseReport {
	if len(s.Releases) <= 1 {
		return nil
	}
	return s.Releases[1:]
}

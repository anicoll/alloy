package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/nativetransform"
	"github.com/anicoll/alloy/internal/publish"
)

type verifyOutput struct {
	Model  *model.ShadowReport `json:"model"`
	Native *NativeReport       `json:"native"`
	Diff   *DifferentialResult `json:"differential"`
	OK     bool                `json:"ok"`
	// Verdict is the one field to read: OK stays true with model gaps and
	// with nothing compared. See differentialVerdict.
	Verdict string `json:"verdict"`
	// Seeded is the -plan-mutate fault of the native side, and SeededFunctions
	// what a drop-summary fault names.
	Seeded          string   `json:"seeded_mutation,omitempty"`
	SeededFunctions []string `json:"seeded_functions,omitempty"`
}

type NativeReport struct {
	Events     []NativeEvent     `json:"events"`
	Violations []NativeViolation `json:"violations"`
	Steps      int               `json:"steps"`
	// Static is the approximate, syntactic instrumentation coverage.
	Static nativetransform.Stats `json:"static_coverage"`
	// PlanMapped / PlanAmbiguous count analyser-proposed releases that were
	// inserted into the instrumentation (whether or not they ran) and those
	// excluded from it.
	PlanMapped int `json:"plan_mapped"`
	// PlanSites are the allocation positions (file:line) of analyser-planned releases.
	PlanSites     []string `json:"plan_sites,omitempty"`
	PlanAmbiguous int      `json:"plan_ambiguous"`
	// Incomplete is true unless the instrumented child ran to completion and
	// printed its report. An incomplete native side proves nothing.
	Incomplete       bool   `json:"incomplete,omitempty"`
	IncompleteReason string `json:"incomplete_reason,omitempty"`

	seedText        string // the line about the seeded plan, or ""
	seededFunctions []string
}

type NativeEvent struct {
	Seq       int    `json:"seq"`
	Goroutine int    `json:"goroutine"`
	Kind      string `json:"kind"`
	ObjectID  int    `json:"object_id"`
	Pos       string `json:"pos,omitempty"`
}

type NativeViolation struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type DifferentialResult struct {
	MatchedPositions []string      `json:"matched_positions"`
	ModelOnlyEvents  []string      `json:"model_only_events"`
	NativeOnlyEvents []string      `json:"native_only_events"`
	ModelViolations  []string      `json:"model_violations"`
	NativeViolations []string      `json:"native_violations"`
	ViolationsMatch  bool          `json:"violations_match"`
	Explained        bool          `json:"explained"`
	Discrepancies    []Discrepancy `json:"discrepancies"`
	Gaps             []string      `json:"gaps"`
	// ModelGaps and NativeGaps count the constructs each side did not
	// model; either makes an absence of discrepancies unverified.
	ModelGaps  int `json:"model_gaps"`
	NativeGaps int `json:"native_gaps"`
}

type Discrepancy struct {
	Category    string `json:"category"`
	Position    string `json:"position"`
	Kind        string `json:"kind"`
	ModelCount  int    `json:"model_count"`
	NativeCount int    `json:"native_count"`
	Detail      string `json:"detail"`
}

func runVerify(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	differential := fs.Bool("differential", false, "enable differential verification (compare model vs native)")
	timeout := fs.Duration("timeout", 30*time.Second, "timeout for the instrumented run; expiry kills it and the result is incomplete")
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	planMode := fs.String("plan", "analyser", "native release plan: analyser or scope")
	planMutate := fs.String("plan-mutate", "", "with -plan=analyser: seed an incorrect plan; 'before' moves each proposed release before its statement; "+planMutations)
	emit := fs.String("emit-fixture", "", "on discrepancy, write a reproducible regression fixture under this directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	patterns := fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"."}
	}

	if !*differential {
		fmt.Fprintf(stderr, "golife verify: must specify -differential flag for differential verification\n")
		return 2
	}

	plan := nativePlan{mode: *planMode, mutate: *planMutate}
	if !plan.verifiable() {
		fmt.Fprintf(stderr, "golife verify: invalid -plan/-plan-mutate (a seed needs -plan=analyser)\n")
		return 2
	}

	// Load the program.
	opts := load.Options{Patterns: patterns, Dir: *dir, Fault: plan.analysisFault()}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife verify: load packages: %v\n", err)
		return 2
	}

	if len(prog.Packages) != 1 {
		fmt.Fprintf(stderr, "golife verify: differential verification supports one root package, loaded %d (declined)\n", len(prog.Packages))
		return 2
	}

	// Run the model shadow.
	modelRep, modelGaps := shadowTranslate(prog)
	if modelGaps != nil {
		for _, g := range modelGaps {
			fmt.Fprintf(stderr, "model path gap: %s\n", g)
		}
	}

	// Run the native shadow (instrumented).
	nativeRep, nativeGaps := runInstrumented(prog, *timeout, plan, stderr)

	// Build the differential result.
	diff := buildDifferential(modelRep, nativeRep, modelGaps, nativeGaps)

	// Verification passes when:
	// 1. Violation sets match, OR
	// 2. The mismatch is explained by model coverage gaps (declared unsupported).
	ok := len(diff.Discrepancies) == 0 && !nativeRep.Incomplete

	out := verifyOutput{
		Model:  modelRep,
		Native: nativeRep,
		Diff:   diff,
		OK:     ok,

		Verdict: differentialVerdict(diff, nativeRep, len(modelRep.Gaps)),
		Seeded:  plan.mutate, SeededFunctions: nativeRep.seededFunctions,
	}

	if *format == "json" {
		if err := publish.JSON(stdout, out, prog.ModuleRoot()); err != nil {
			fmt.Fprintf(stderr, "golife verify: encode json: %v\n", err)
			return 1
		}
		if !ok {
			return 1 // same status as the text format
		}
		return 0
	}

	// Text format following the issue's §6 example report structure.
	fmt.Fprintf(stdout, "Alloy — Differential Lifetime Verification\n")
	fmt.Fprintf(stdout, "mode: %s\n", differentialModeLabel())
	if nativeRep.seedText != "" {
		fmt.Fprintln(stdout, nativeRep.seedText)
	}
	fmt.Fprintln(stdout)

	// Aggregate counts per the §6 format.
	modelCounts := make(map[string]int)
	nativeCounts := make(map[string]int)
	for _, ev := range modelRep.Events {
		modelCounts[ev.Kind]++
	}
	for _, ev := range nativeRep.Events {
		nativeCounts[ev.Kind]++
	}

	count := func(codes ...string) int {
		n := 0
		for _, v := range nativeRep.Violations {
			for _, c := range codes {
				if v.Code == c {
					n++
				}
			}
		}
		return n
	}
	pct := func(a, b int) string {
		if b == 0 {
			return "n/a"
		}
		if a > b {
			a = b
		}
		return fmt.Sprintf("%.1f%%", 100*float64(a)/float64(b))
	}
	st := nativeRep.Static
	fmt.Fprintf(stdout, "Allocation sites (static)           %6d\n", st.AllocSites)
	fmt.Fprintf(stdout, "Dynamic allocations observed        %6d\n", nativeCounts["alloc"])
	fmt.Fprintf(stdout, "Logical releases                    %6d\n", nativeCounts["release"]+nativeCounts["duplicate_release"])
	fmt.Fprintf(stdout, "Observed accesses                   %6d\n", nativeCounts["access"]+nativeCounts["access_after_release"])
	fmt.Fprintf(stdout, "\nAccess after release                %6d\n", count("use_after_free"))
	fmt.Fprintf(stdout, "Duplicate release                   %6d\n", count("double_release"))
	fmt.Fprintf(stdout, "Unordered release                   %6d\n", count("unsynchronized_release"))
	fmt.Fprintf(stdout, "Outstanding release at exit         %6d\n", count("outstanding_release"))
	fmt.Fprintf(stdout, "Model discrepancies                 %6d\n", len(out.Diff.Discrepancies))
	fmt.Fprintf(stdout, "\nInstrumented allocation coverage    %6s (approximate, syntactic)\n", pct(st.AllocInstrumented, st.AllocSites))
	fmt.Fprintf(stdout, "Instrumented access coverage        %6s (approximate, syntactic)\n", pct(st.AccessInstrumented, st.AccessSites))
	fmt.Fprintf(stdout, "Analyser releases instrumented       %6d\n", nativeRep.PlanMapped)
	if unval := st.AllocSites - nativeRep.PlanMapped; unval > 0 {
		fmt.Fprintf(stdout, "Sites without an instrumented release %4d (no analyser release proposed or plan ambiguous; not validating the analyser)\n", unval)
	}
	fmt.Fprintf(stdout, "Ambiguous release plans (excluded)  %6d\n", nativeRep.PlanAmbiguous)
	fmt.Fprintf(stdout, "Unsupported constructs              %6d (native %d, model %d)\n", out.Diff.ModelGaps+out.Diff.NativeGaps, out.Diff.NativeGaps, out.Diff.ModelGaps)
	if st.AllocInstrumented < st.AllocSites {
		fmt.Fprintf(stdout, "Unverified allocation sites         %6d\n", st.AllocSites-st.AllocInstrumented)
	}
	fmt.Fprintf(stdout, "\nViolation classes:\n  model:  %v\n  native: %v\n", out.Diff.ModelViolations, out.Diff.NativeViolations)
	fmt.Fprintf(stdout, "Matched allocation sites: %d (model-only %d, native-only %d)\n",
		len(out.Diff.MatchedPositions), len(out.Diff.ModelOnlyEvents), len(out.Diff.NativeOnlyEvents))
	for _, v := range nativeRep.Violations {
		fmt.Fprintf(stdout, "  native %s: %s\n", v.Code, v.Message)
	}
	if out.OK {
		fmt.Fprintf(stdout, "\n%s\n", differentialConclusion(out.Diff))
		if len(out.Diff.Gaps) > 0 {
			fmt.Fprintf(stdout, "\nGAPS:\n")
			for _, g := range out.Diff.Gaps {
				fmt.Fprintf(stdout, "  %s\n", g)
			}
		}
		return 0
	}

	fmt.Fprintf(stdout, "\n✗ DIFFERENTIAL VERIFICATION FAILED\n")
	if nativeRep.Incomplete {
		fmt.Fprintf(stdout, "INCOMPLETE: %s; no claim is made about violations\n", nativeRep.IncompleteReason)
	}
	if *emit != "" {
		if path, err := emitFixture(*emit, prog, out); err != nil {
			fmt.Fprintf(stderr, "golife verify: emit fixture: %v\n", err)
		} else {
			fmt.Fprintf(stdout, "regression fixture written: %s\n", path)
		}
	}
	if len(out.Diff.Discrepancies) > 0 {
		fmt.Fprintf(stdout, "\nDISCREPANCIES:\n")
		for _, d := range out.Diff.Discrepancies {
			if d.Position != "" {
				fmt.Fprintf(stdout, "  [%s] %s %s: %s\n", d.Category, d.Kind, d.Position, d.Detail)
			} else {
				fmt.Fprintf(stdout, "  [%s] %s\n", d.Category, d.Detail)
			}
		}
	}
	if len(out.Diff.Gaps) > 0 {
		fmt.Fprintf(stdout, "\nGAPS:\n")
		for _, g := range out.Diff.Gaps {
			fmt.Fprintf(stdout, "  %s\n", g)
		}
	}
	return 1
}

func differentialModeLabel() string {
	return "model + native instrumented"
}

// runInstrumented executes the instrumented program and returns its events.
func runInstrumented(prog *load.Program, timeout time.Duration, plan nativePlan, stderr *os.File) (*NativeReport, []string) {
	seedText := plan.seedText(nil)
	// fail reports why the instrumented run could not be set up. Every such
	// outcome is incomplete: the differential must not read it as "no violations".
	fail := func(format string, a ...any) (*NativeReport, []string) {
		reason := fmt.Sprintf(format, a...)
		fmt.Fprintln(stderr, strings.TrimSpace(reason))
		return &NativeReport{Events: []NativeEvent{}, Violations: []NativeViolation{}, Incomplete: true, IncompleteReason: strings.TrimSpace(reason), seedText: seedText},
			[]string{"the instrumented run did not complete: " + strings.TrimSpace(reason)}
	}
	// Read all Go files in the package.
	pkg := prog.Packages[0] // runVerify declines any other count
	files, err := readPackage(pkg)
	if err != nil {
		return fail("golife verify: %v\n", err)
	}

	// Transform each file with instrumentation.
	transformOpts := nativetransform.DefaultOptions()
	var instrumentedFiles []string
	var unsupported []string
	stored, leaving := storedReferenceGaps(pkg, stderr)
	unsupported = append(opaqueChannelGaps(pkg, stderr), stored...)
	var built releasePlan
	var seededFunctions []string
	if plan.mode == "analyser" {
		ctx := analysis.Build(prog)
		if err := ctx.Graph.FaultApplies(); err != nil {
			return fail("golife verify: -plan-mutate=%s: %v\n", plan.mutate, err)
		}
		built = plan.build(ctx)
		gap, err := plan.seedGap(prog, ctx, built)
		if err != nil {
			return fail("golife verify: -plan-mutate=%s: %v\n", plan.mutate, err)
		}
		if gap != "" {
			unsupported = append(unsupported, gap)
		}
		seedText, seededFunctions = plan.seedText(ctx.Graph), ctx.Graph.FaultFunctions()
	}
	var static nativetransform.Stats
	planMapped, planAmbiguous := 0, 0
	var planSites []string
	for _, p := range built.releases {
		planSites = append(planSites, fmt.Sprintf("%s:%d", p.File, p.AllocLine))
	}
	transformOpts.Plan = built.releases
	transformOpts.Leaving = leaving
	transformOpts.PlanMutate = plan.mutate
	for i, result := range nativetransform.TransformPackage(files, transformOpts) {
		if len(result.Errors) > 0 {
			return fail("golife verify: transform %s: %v\n", files[i].Name, result.Errors[0])
		}
		instrumentedFiles = append(instrumentedFiles, string(result.Code))
		unsupported = append(unsupported, result.Unsupported...)
		unsupported = append(unsupported, result.Plan.Gaps...)
		planMapped += result.Plan.Mapped
		planAmbiguous += result.Plan.Ambiguous
		static.AllocSites += result.Stats.AllocSites
		static.AllocInstrumented += result.Stats.AllocInstrumented
		static.AccessSites += result.Stats.AccessSites
		static.AccessInstrumented += result.Stats.AccessInstrumented
	}

	if len(instrumentedFiles) == 0 {
		return fail("golife verify: no files to instrument")
	}

	// Create a temporary directory for the instrumented code.
	tmpDir, err := os.MkdirTemp("", "alloy-verify-native-*")
	if err != nil {
		return fail("golife verify: temp dir: %v\n", err)
	}
	defer os.RemoveAll(tmpDir)

	// Write the instrumented files to the temp directory.
	instrumentedPaths, err := writeInstrumented(tmpDir, instrumentedFiles)
	if err != nil {
		return fail("golife verify: write: %v\n", err)
	}

	// Create a go.mod file for the instrumented code.
	alloyRoot, err := findAlloyRoot()
	if err != nil {
		return fail("golife verify: %v\n", err)
	}

	goMod := `module alloy/shadow/native

go 1.21

require github.com/anicoll/alloy v0.0.0

replace github.com/anicoll/alloy => ` + alloyRoot

	goModPath := filepath.Join(tmpDir, "go.mod")
	if err := os.WriteFile(goModPath, []byte(goMod), 0644); err != nil {
		return fail("golife verify: go.mod: %v\n", err)
	}

	// Run go mod tidy to ensure dependencies are correct.
	tidy := runBounded(tmpDir, buildStepTimeout, "go", "mod", "tidy")
	if tidy.Err != nil {
		return fail("golife verify: go mod tidy failed%s: %v\n%s\n", timedOutNote(tidy, buildStepTimeout), tidy.Err, tidy.Output)
	}

	// Build the instrumented code.
	build := runBounded(tmpDir, buildStepTimeout, "go", slices.Concat([]string{"build", "-o", filepath.Join(tmpDir, "instrumented")}, prog.Options.BuildFlags, languageFlags(pkg), instrumentedPaths)...)
	if build.Err != nil {
		return fail("golife verify: build failed%s: %v\n%s\n", timedOutNote(build, buildStepTimeout), build.Err, build.Output)
	}

	// Run the instrumented code.
	run := runBounded(tmpDir, timeout, filepath.Join(tmpDir, "instrumented"))

	output := string(run.Output)
	unsupported = append(unsupported, parseNativeGaps(output)...)
	reported := strings.Contains(output, nativetransform.ReportSentinel)
	// Positive rule: the run is complete only if the child ran to the end by
	// itself with exit status 0 and printed its report.
	incomplete, reason := false, ""
	switch {
	case run.TimedOut:
		incomplete, reason = true, fmt.Sprintf("the instrumented program timed out after %v and was killed (-timeout)", timeout)
	case !reported:
		incomplete, reason = true, "the instrumented program ended without producing its report; absence of violations proves nothing"
	case run.Err != nil:
		incomplete, reason = true, fmt.Sprintf("the instrumented program did not exit cleanly: %v", run.Err)
	}
	if incomplete {
		unsupported = append(unsupported, reason)
		fmt.Fprintf(stderr, "golife verify: %s\n", reason)
	}

	// Parse the output to see if there are any violations.
	// The instrumented code prints violations as "ALLOY LIFETIME VIOLATION: code - message" lines.
	var violations []NativeViolation
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ALLOY LIFETIME VIOLATION:") {
			// Parse "ALLOY LIFETIME VIOLATION: code - message"
			prefix := "ALLOY LIFETIME VIOLATION: "
			if idx := strings.Index(line, prefix); idx >= 0 {
				rest := line[idx+len(prefix):]
				if dash := strings.Index(rest, " - "); dash >= 0 {
					code := rest[:dash]
					message := rest[dash+3:]
					violations = append(violations, NativeViolation{
						Code:    code,
						Message: message,
					})
				}
			}
		}
	}

	events, _ := parseNativeOutput(output)

	return &NativeReport{
		Events:     events,
		Violations: violations,
		Steps:      len(events),
		Static:     static,
		Incomplete: incomplete, IncompleteReason: reason,
		PlanMapped: planMapped, PlanAmbiguous: planAmbiguous, PlanSites: planSites,
		seedText: seedText, seededFunctions: seededFunctions,
	}, unsupported
}

// violationClass folds model and native violation codes into the shared
// lifetime-constraint classes the two sides can be compared on.
func violationClass(code string) string {
	switch code {
	case "use_after_free", "access_after_release", "use_after_release":
		return "access_after_release"
	case "double_release", "duplicate_release":
		return "duplicate_release"
	case "unsynchronized_release", "concurrent_release":
		return "unordered_release"
	case "outstanding_release":
		return "outstanding_release"
	}
	return ""
}

// buildDifferential compares the model's permitted behaviours with the
// natively observed execution. Exact trace equality is too strict (the two
// sides differ in granularity and schedule), so it compares:
//   - lifetime-violation classes (access after release, duplicate release,
//     release unordered with an access);
//   - per allocation site, whether native saw accesses the model did not.
//
// A native violation the model did not predict is a discrepancy unless the
// model declared a gap (unsupported construct), in which case it is reported
// as unverified rather than passed silently.
func buildDifferential(model *model.ShadowReport, native *NativeReport, modelGaps, nativeGaps []string) *DifferentialResult {
	result := &DifferentialResult{
		MatchedPositions: []string{},
		ModelOnlyEvents:  []string{},
		NativeOnlyEvents: []string{},
		Discrepancies:    []Discrepancy{},
		Gaps:             []string{},
	}
	result.Gaps = append(result.Gaps, modelGaps...)
	result.Gaps = append(result.Gaps, nativeGaps...)
	result.Gaps = append(result.Gaps, model.Unsupported...)
	result.ModelGaps = len(modelGaps) + len(model.Unsupported)
	result.NativeGaps = len(nativeGaps)

	modelViol := map[string]bool{}
	nativeViol := map[string]bool{}
	for _, v := range model.Violations {
		if c := violationClass(v.Code); c != "" {
			modelViol[c] = true
		}
	}
	for _, v := range native.Violations {
		if c := violationClass(v.Code); c != "" {
			nativeViol[c] = true
		}
	}
	result.ModelViolations = sortedKeys(modelViol)
	result.NativeViolations = sortedKeys(nativeViol)
	result.ViolationsMatch = equalStringSlices(result.ModelViolations, result.NativeViolations)

	modelDeclaredGap := len(model.Unsupported) > 0 || len(modelGaps) > 0

	// Per-site access counts at matched allocation positions.
	type site struct{ modelAcc, nativeAcc int }
	sites := map[string]*site{}
	nativeSite := map[int]string{} // object id -> alloc position
	modelSite := map[int]string{}
	get := func(pos string) *site {
		if sites[pos] == nil {
			sites[pos] = &site{}
		}
		return sites[pos]
	}
	for _, ev := range native.Events {
		if ev.Kind == "alloc" {
			nativeSite[ev.ObjectID] = ev.Pos
			get(ev.Pos)
		}
	}
	for _, ev := range model.Events {
		if ev.Kind == "alloc" {
			modelSite[ev.ObjectID] = ev.Pos
			get(ev.Pos)
		}
	}
	for _, ev := range native.Events {
		if ev.Kind == "access" || ev.Kind == "access_after_release" {
			if pos, ok := nativeSite[ev.ObjectID]; ok {
				get(pos).nativeAcc++
			}
		}
	}
	for _, ev := range model.Events {
		if ev.Kind == "access" || ev.Kind == "access_after_release" {
			if pos, ok := modelSite[ev.ObjectID]; ok {
				get(pos).modelAcc++
			}
		}
	}
	for _, pos := range sortedSiteKeys(sites) {
		st := sites[pos]
		_, inModel := findPos(modelSite, pos)
		_, inNative := findPos(nativeSite, pos)
		switch {
		case inModel && inNative:
			result.MatchedPositions = append(result.MatchedPositions, pos)
			if st.nativeAcc > st.modelAcc && modelDeclaredGap {
				result.Explained = true
			} else if st.nativeAcc > st.modelAcc {
				result.Discrepancies = append(result.Discrepancies, Discrepancy{
					Category: "untracked_access", Position: pos, Kind: "access",
					ModelCount: st.modelAcc, NativeCount: st.nativeAcc,
					Detail: "native observed more accesses than the model; potential cause: access omitted by the SSA frontend",
				})
			}
		case inNative:
			result.NativeOnlyEvents = append(result.NativeOnlyEvents, pos+":alloc")
			if modelDeclaredGap {
				result.Explained = true
			} else {
				result.Discrepancies = append(result.Discrepancies, Discrepancy{
					Category: "native_path_absent_from_model", Position: pos, Kind: "alloc", NativeCount: 1,
					Detail: "native execution allocated here; the model never reached this site and declared no gap",
				})
			}
		default:
			result.ModelOnlyEvents = append(result.ModelOnlyEvents, pos+":alloc")
		}
	}

	// Discrepancies against the analyser's own release plan: a violation on
	// an allocation whose release the analyser proposed.
	planned := map[string]bool{}
	for _, s := range native.PlanSites {
		planned[s] = true
	}
	for _, v := range native.Violations {
		site := allocatedAt(v.Message)
		if site == "" || !planned[site] {
			continue
		}
		switch violationClass(v.Code) {
		case "access_after_release", "duplicate_release":
			result.Discrepancies = append(result.Discrepancies, Discrepancy{
				Category: "release_precedes_access", Position: site, Kind: v.Code, NativeCount: 1,
				Detail: "a proposed release precedes a native access: " + v.Message,
			})
		case "unordered_release":
			result.Discrepancies = append(result.Discrepancies, Discrepancy{
				Category: "model_assumed_synchronization_absent", Position: site, Kind: v.Code, NativeCount: 1,
				Detail: "the plan assumes the release is ordered after every access, but no observed synchronization orders it: " + v.Message,
			})
		}
	}

	// Violation classes native observed that the model did not predict.
	for _, c := range result.NativeViolations {
		if !modelViol[c] {
			if modelDeclaredGap {
				result.Explained = true
			} else {
				result.Discrepancies = append(result.Discrepancies, Discrepancy{
					Category: "native_violation_unpredicted", Kind: c, NativeCount: 1,
					Detail: fmt.Sprintf("native observed %s; the model predicted none and declared no gap", c),
				})
			}
		}
	}
	// Violation classes the model predicted that native did not observe are
	// informational: the instrumented run may not exercise that path.
	for _, c := range result.ModelViolations {
		if !nativeViol[c] {
			result.Gaps = append(result.Gaps, fmt.Sprintf("model predicted %s; not observed natively (path may be unexercised)", c))
		}
	}
	return result
}

func findPos(m map[int]string, pos string) (int, bool) {
	for id, p := range m {
		if p == pos {
			return id, true
		}
	}
	return 0, false
}

func sortedSiteKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// sortedKeys returns the sorted keys of a map.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// equalStringSlices returns true if two string slices have the same elements.
func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := make(map[string]int)
	for _, v := range a {
		m[v]++
	}
	for _, v := range b {
		m[v]--
		for m[v] == 0 {
			delete(m, v)
			break
		}
	}
	return len(m) == 0
}

// extractPos extracts the position from a "pos:kind" key.
// Position format is "file.go:line", kind has no colons.
func extractPos(key string) string {
	// Find the last colon (separates pos from kind).
	lastColon := -1
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] == ':' {
			lastColon = i
			break
		}
	}
	if lastColon > 0 {
		return key[:lastColon]
	}
	return key
}

// extractKind extracts the kind from a "pos:kind" key.
func extractKind(key string) string {
	// Find the last colon (separates pos from kind).
	lastColon := -1
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] == ':' {
			lastColon = i
			break
		}
	}
	if lastColon >= 0 && lastColon+1 < len(key) {
		return key[lastColon+1:]
	}
	return ""
}

// emitFixture writes the analysed package sources plus the differential
// result as a regression fixture, so a discrepancy can be replayed with
// `golife verify -differential -dir <fixture> .` and kept under testdata.
func emitFixture(root string, prog *load.Program, out verifyOutput) (string, error) {
	if len(prog.Packages) == 0 {
		return "", fmt.Errorf("no package loaded")
	}
	name := "discrepancy_" + prog.Packages[0].Name
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for _, pkg := range prog.Packages {
		for _, path := range pkg.GoFiles {
			data, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			if err := os.WriteFile(filepath.Join(dir, filepath.Base(path)), data, 0o644); err != nil {
				return "", err
			}
		}
	}
	// A standalone module so the fixture replays from any location.
	mod := "module alloy/fixture/" + prog.Packages[0].Name + "\n\ngo 1.21\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		return "", err
	}
	// Event ordering and violations make the diagnostic replayable.
	exp, err := json.MarshalIndent(struct {
		Differential     *DifferentialResult `json:"differential"`
		NativeEvents     []NativeEvent       `json:"native_events"`
		NativeViolations []NativeViolation   `json:"native_violations"`
	}{out.Diff, out.Native.Events, out.Native.Violations}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "expected_differential.json"), append(exp, '\n'), 0o644); err != nil {
		return "", err
	}
	return dir, nil
}

// allocatedAt extracts the "allocated at file:line" position from a native
// violation message.
func allocatedAt(msg string) string {
	const key = "allocated at "
	i := strings.Index(msg, key)
	if i < 0 {
		return ""
	}
	rest := msg[i+len(key):]
	end := strings.IndexAny(rest, ";) ")
	if end < 0 {
		return rest
	}
	return rest[:end]
}

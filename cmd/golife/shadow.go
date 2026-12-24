package main

import (
	"debug/buildinfo"
	"errors"
	"flag"
	"fmt"
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/model/frontend"
	"github.com/anicoll/alloy/internal/nativetransform"
	"github.com/anicoll/alloy/internal/publish"
)

type shadowOutput struct {
	*model.ShadowReport
	// ScheduleExhaustive is always false: the shadow run follows one
	// deterministic schedule, so `complete` means that schedule terminated.
	ScheduleExhaustive bool             `json:"schedule_exhaustive"`
	TargetExecution    *targetExecution `json:"target_execution,omitempty"`
}

type targetExecution struct {
	ExitCode int    `json:"exit_code"`
	Output   string `json:"output,omitempty"`
	Error    string `json:"error,omitempty"`
	// Completed is true only when the target ran to the end on its own
	// (any exit status); a timeout kill or launch failure is not completion.
	Completed bool `json:"completed"`
	TimedOut  bool `json:"timed_out,omitempty"`
}

func runShadow(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("run -shadow", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	shadow := fs.String("shadow", "model", "shadow mode: model (SSA) or native (instrumented)")
	execute := fs.Bool("exec", false, "also execute the target under stock Go with a timeout")
	timeout := fs.Duration("timeout", 30*time.Second, "timeout for the executed target (-exec) or the instrumented run (-shadow=native); expiry kills the whole process group and the result is incomplete")
	progArgs := fs.String("program-args", "", "native mode: space-separated arguments for the instrumented program (e.g. a smaller workload size)")
	planMode := fs.String("plan", "analyser", "native mode: release plan, analyser (validate the analyser's proposed releases), reclaim (validate iteration-scoped buffer-reuse plans), regions (validate iteration cohort region plans, emitting region events), generations (validate append storage-generation plans), slots (validate container-slot replacement plans) or scope (scope exit / nil assignment only)")
	planMutate := fs.String("plan-mutate", "", "native mode: seed an incorrect plan; 'before' moves each proposed release before its statement (analyser), 'early' releases each reuse buffer after the statement following its allocation, 'force' also plans declined loop buffers (reclaim), 'retire' claims every replaced generation dead and 'retire-always' retires the old header's storage after every append (generations); 'retire' claims every replaced slot value dead (slots); "+planMutations)
	overhead := fs.Bool("overhead", false, "native mode: also measure instrumentation overhead against the uninstrumented program")
	race := fs.Bool("race", false, "native mode: build the instrumented program with the Go race detector (reported as a coverage gap: it cannot find races in the original program)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *shadow != "model" && *shadow != "native" {
		fmt.Fprintf(stderr, "golife run -shadow: mode must be 'model' or 'native', got %q\n", *shadow)
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife run -shadow: -format must be text or json, got %q\n", *format)
		return 2
	}

	patterns := fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"."}
	}

	if *shadow == "native" {
		plan := nativePlan{mode: *planMode, mutate: *planMutate}
		if !plan.valid() {
			fmt.Fprintf(stderr, "golife run -shadow=native: invalid -plan/-plan-mutate\n")
			return 2
		}
		return runShadowNative(strings.Fields(*progArgs), *dir, patterns, *timeout, *tags, *execute, *race, *overhead, plan, *format, stdout, stderr)
	}

	// Model mode (existing implementation).
	opts := load.Options{Patterns: patterns, Dir: *dir}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife run -shadow: %v\n", err)
		return 1
	}

	rep, gaps := shadowTranslate(prog)
	rep.Gaps = append(rep.Gaps, gaps...)

	out := shadowOutput{ShadowReport: rep}
	execFailed := false
	if *execute {
		out.TargetExecution = executeTarget(*dir, patterns, *timeout)
		if !out.TargetExecution.Completed {
			reason := fmt.Sprintf("target execution did not complete: %s", out.TargetExecution.Error)
			rep.Complete = false
			rep.Gaps = append(rep.Gaps, reason)
			execFailed = true
		}
	}

	if *format == "json" {
		if code := encodeOrErr(stdout, prog.ModuleRoot(), out, stderr, "golife run -shadow"); code != 0 {
			return code
		}
		if execFailed {
			return 1
		}
		return 0
	}
	renderShadow(stdout, out)
	if execFailed {
		fmt.Fprintf(stderr, "golife run -shadow -exec: %s\n", out.TargetExecution.Error)
		return 1
	}
	return 0
}

func shadowTranslate(prog *load.Program) (*model.ShadowReport, []string) {
	var gaps []string
	if len(prog.Packages) != 1 {
		gaps = append(gaps, fmt.Sprintf("shadow frontend supports one root package, loaded %d", len(prog.Packages)))
		return &model.ShadowReport{Unsupported: []string{"multiple root packages"}, Gaps: gaps}, gaps
	}
	files := map[string]string{}
	for _, path := range prog.Packages[0].GoFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			gaps = append(gaps, fmt.Sprintf("read %s: %v", path, err))
			continue
		}
		files[pathBase(path)] = string(data)
	}
	modelProg, unsupported := frontend.Translate(files)
	_ = unsupported // carried on modelProg.Unsupported / the shadow report
	return model.ShadowRun(modelProg, model.Options{}), gaps
}

// runShadowNative implements native shadow mode by instrumenting and running the target.
// raceGap qualifies every -race run: a silent race detector would otherwise
// read as a second clean result (issue #121).
const raceGap = "-race cannot find races in the original program on an instrumented build: the tracker's mutex orders goroutines that the program does not; run `go run -race` on the uninstrumented program"

func builtWithRace(binary string) bool {
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return false
	}
	return slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
}

func runShadowNative(progArgs []string, dir string, patterns []string, timeout time.Duration, tags string, execute, race, overhead bool, plan nativePlan, format string, stdout, stderr *os.File) int {
	opts := load.Options{Patterns: patterns, Dir: dir, Fault: plan.analysisFault()}
	if tags != "" {
		opts.BuildFlags = []string{"-tags=" + tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: %v\n", err)
		return 1
	}

	if len(prog.Packages) != 1 {
		fmt.Fprintf(stderr, "golife run -shadow=native: single package support only\n")
		return 2
	}

	pkg := prog.Packages[0]

	// Read all Go files in the package.
	files, err := readPackage(pkg)
	if err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: %v\n", err)
		return 1
	}

	// Transform each file with instrumentation.
	transformOpts := nativetransform.DefaultOptions()
	var releasePlan []nativetransform.PlannedRelease
	var appendPlan []nativetransform.PlannedAppend
	var slotPlan []nativetransform.PlannedSlot
	var slotReads []nativetransform.PlannedSlotRead
	var slotGetters []string
	var planSites []planSiteStatus
	// One shared context for whichever plan builder this run needs.
	ctx := analysis.Build(prog)
	if err := ctx.Graph.FaultApplies(); err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: -plan-mutate=%s: %v\n", plan.mutate, err)
		return 2
	}
	switch plan.mode {
	case "analyser":
		releasePlan = buildReleasePlanWith(ctx, toolVersion)
	case "reclaim":
		releasePlan, planSites, _ = buildReclaimReleasePlanWith(ctx, plan.mutate)
	case "regions":
		releasePlan, planSites = buildRegionReleasePlanWith(ctx, plan.mutate)
	case "generations":
		appendPlan = buildAppendPlanWith(ctx, plan.mutate)
	case "slots":
		slotPlan, slotReads, slotGetters = buildSlotPlanWith(ctx, plan.mutate)
	}
	var instrumentedFiles []string
	nativeGaps := opaqueChannelGaps(pkg, stderr) // NATIVE-OPAQUE-001: fail closed on channels crossing uninstrumented boundaries
	var planMapped, planAmbiguous, unobserved int
	stored, leaving := storedReferenceGaps(pkg, stderr) // #121: fail closed on references the tracker loses
	nativeGaps = append(nativeGaps, stored...)
	unobserved += len(stored)
	transformOpts.Plan = releasePlan
	transformOpts.Leaving = leaving
	transformOpts.Appends = appendPlan
	transformOpts.Slots, transformOpts.SlotReads, transformOpts.SlotGetters = slotPlan, slotReads, slotGetters
	transformOpts.PlanMutate = plan.mutate
	for i, result := range nativetransform.TransformPackage(files, transformOpts) {
		if len(result.Errors) > 0 {
			fmt.Fprintf(stderr, "golife run -shadow=native: transform %s: %v\n", files[i].Name, result.Errors[0])
			return 1
		}
		instrumentedFiles = append(instrumentedFiles, string(result.Code))
		planMapped += result.Plan.Mapped
		unobserved += result.Unobserved
		planAmbiguous += result.Plan.Ambiguous
		for _, g := range result.Plan.Gaps {
			nativeGaps = append(nativeGaps, g)
			fmt.Fprintf(stderr, "native shadow gap: %s\n", g)
		}
		for _, u := range result.Unsupported {
			nativeGaps = append(nativeGaps, u)
			fmt.Fprintf(stderr, "native shadow gap: %s\n", u)
		}
	}

	if len(instrumentedFiles) == 0 {
		fmt.Fprintf(stderr, "golife run -shadow=native: no files to instrument\n")
		return 1
	}

	// Create a temporary directory for the instrumented code.
	tmpDir, err := os.MkdirTemp("", "alloy-shadow-native-*")
	if err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: temp dir: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmpDir)

	// Write the instrumented files to the temp directory.
	instrumentedPaths, err := writeInstrumented(tmpDir, instrumentedFiles)
	if err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: write: %v\n", err)
		return 1
	}

	// Create a go.mod file for the instrumented code.
	// Use the absolute path of the alloy module for the replace directive.
	// The alloy module is the one containing the nativeshadow package.
	alloyRoot, err := findAlloyRoot()
	if err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: %v\n", err)
		return 1
	}

	// A package inside the alloy module keeps its import path so it may import
	// the module's internal packages (as the benchmark workloads do).
	modulePath := "alloy/shadow/native"
	if strings.HasPrefix(pkg.PkgPath, "github.com/anicoll/alloy/") {
		modulePath = pkg.PkgPath + "_shadow" // distinct from the real package (go reports an ambiguous import otherwise)
	}
	goMod := `module ` + modulePath + `

go 1.21

require github.com/anicoll/alloy v0.0.0

replace github.com/anicoll/alloy => ` + alloyRoot

	goModPath := filepath.Join(tmpDir, "go.mod")
	if err := os.WriteFile(goModPath, []byte(goMod), 0644); err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: go.mod: %v\n", err)
		return 1
	}

	// Run go mod tidy to ensure dependencies are correct.
	tidy := runBounded(tmpDir, buildStepTimeout, "go", "mod", "tidy")
	if tidy.Err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: go mod tidy failed%s: %v\n%s\n", timedOutNote(tidy, buildStepTimeout), tidy.Err, tidy.Output)
		return 1
	}

	// Build the instrumented code.
	// The files keep their //go:build lines, so they need the same tags.
	buildArgs := append([]string{"build", "-o", filepath.Join(tmpDir, "instrumented")}, opts.BuildFlags...)
	buildArgs = append(buildArgs, languageFlags(pkg)...)
	if race {
		buildArgs = append(buildArgs, "-race")
	}
	build := runBounded(tmpDir, buildStepTimeout, "go", append(buildArgs, instrumentedPaths...)...)
	if build.Err != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: build failed%s: %v\n%s\n", timedOutNote(build, buildStepTimeout), build.Err, build.Output)
		return 1
	}

	// GOFLAGS can turn the detector on without the flag, so ask the binary.
	race = race || builtWithRace(filepath.Join(tmpDir, "instrumented"))

	// Run the instrumented code.
	run := runBounded(tmpDir, timeout, filepath.Join(tmpDir, "instrumented"), progArgs...)
	runErr := run.Err
	if run.TimedOut {
		runErr = fmt.Errorf("timed out after %v and was killed", timeout)
	}

	output := string(run.Output)
	events, violations := parseNativeOutput(output)
	nativeGaps = append(nativeGaps, parseNativeGaps(output)...)
	if race {
		nativeGaps = append(nativeGaps, raceGap)
		fmt.Fprintf(stderr, "native shadow gap: %s\n", raceGap)
	}
	reported := strings.Contains(output, nativetransform.ReportSentinel)
	if !reported {
		nativeGaps = append(nativeGaps, "the instrumented program ended without producing its report (exit from a goroutine, log.Fatal, signal or crash); absence of violations proves nothing")
	}
	if run.TimedOut {
		nativeGaps = append(nativeGaps, fmt.Sprintf("the instrumented program timed out after %v and was killed (-timeout); the run is incomplete", timeout))
	}
	allocs, releases, accesses := countKinds(events)

	var ovh *overheadReport
	if overhead {
		var oerr error
		ovh, oerr = measureOverhead(tmpDir, pkg.Types.GoVersion(), opts.BuildFlags, files, filepath.Join(tmpDir, "instrumented"), 5)
		if oerr != nil {
			fmt.Fprintf(stderr, "golife run -shadow=native: overhead: %v\n", oerr)
		}
	}

	if format == "json" {
		rep := nativeJSON{
			Mode: "native", AllocationsObserved: allocs, LogicalReleases: releases, AccessesObserved: accesses,
			Violations: len(violations), ViolationDetails: violations,
			CoverageGaps: len(nativeGaps), Gaps: nativeGaps,
			PlanValidated: planMapped, PlanAmbiguous: planAmbiguous,
			PlanSites:     stampSources(ctx, resolvePlanSites(planSites, events, violations, unobserved > 0)),
			Regions:       summariseRegions(events),
			Generations:   summariseGenerations(events),
			Complete:      reported && run.Completed() && runErr == nil && len(nativeGaps) == 0,
			Scope:         nativeScope,
			ReportMissing: !reported,
			Overhead:      ovh,
		}
		if code := encodeOrErr(stdout, prog.ModuleRoot(), rep, stderr, "golife run -shadow=native"); code != 0 {
			return code
		}
		if len(violations) > 0 || runErr != nil || !reported {
			return 1
		}
		return 0
	}

	// Display the instrumented program's output.
	fmt.Fprintln(stdout, "ALLOY NATIVE SHADOW")
	fmt.Fprintln(stdout, "mode: logical shadow only; physical deallocation disabled (stock Go GC retained)")
	fmt.Fprintln(stdout, strings.TrimSpace(strings.ReplaceAll(output, nativetransform.ReportSentinel+"\n", "")))
	if ovh != nil {
		fmt.Fprintf(stdout, "\nInstrumentation overhead (measured separately, median of %d runs):\n  baseline %.1f ms, instrumented %.1f ms, ratio %.2fx\n  includes process start and the event report printed at exit\n",
			ovh.Runs, ovh.BaselineMillis, ovh.NativeMillis, ovh.Ratio)
	}

	if len(violations) > 0 {
		var mv []model.ShadowViolation
		for _, v := range violations {
			mv = append(mv, model.ShadowViolation{Code: v.Code, Message: v.Message})
		}
		report := shadowOutput{ShadowReport: &model.ShadowReport{
			Sound:      false,
			Complete:   false,
			Violations: mv,
			Gaps:       []string{"native shadow: violations found"},
		}}
		renderShadow(stdout, report)
		fmt.Fprintln(stdout, "\nExecution trace (observed order; G = goroutine index):")
		for _, e := range events {
			fmt.Fprintf(stdout, "  %d. G%d %s #%d %s\n", e.Seq, e.Goroutine, e.Kind, e.ObjectID, e.Pos)
		}
		return 1
	}

	if run.TimedOut || !reported {
		fmt.Fprintf(stdout, "\nAnalysis FAILED — the instrumented program ended without producing its report; no claim is made about violations (exit status: %v)\n", runErr)
		return 1
	}

	// If the program failed to run (and no violations were found), report the error.
	if runErr != nil {
		fmt.Fprintf(stderr, "golife run -shadow=native: run failed: %v\n", runErr)
		return 1
	}

	if len(nativeGaps) > 0 {
		// A gap is a construct the instrumentation did not model: an absent
		// violation is then not evidence of safety for that construct.
		fmt.Fprintf(stdout, "\nAnalysis incomplete — no violations observed, but %d coverage gap(s) leave parts of the program unverified\n", len(nativeGaps))
		return 0
	}
	fmt.Fprintln(stdout, "\n"+nativeCleanText)
	return 0
}

// readPackage reads the package's Go files in name order, the order in which
// the go command compiles them (and so initialises their variables).
func readPackage(pkg *packages.Package) ([]nativetransform.SourceFile, error) {
	var files []nativetransform.SourceFile
	for _, path := range pkg.GoFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		files = append(files, nativetransform.SourceFile{Name: filepath.Base(path), Src: data})
	}
	slices.SortFunc(files, func(a, b nativetransform.SourceFile) int { return strings.Compare(a.Name, b.Name) })
	return files, nil
}

// languageFlags keeps the loop variables of a module older than Go 1.22, which
// all iterations share. The instrumented files are built by name, so the go
// command would give them the toolchain's own language version. Their go.mod
// cannot lower it: it is raised to the version the alloy module needs. Go 1.21
// stands for every older version, because the instrumentation needs generics.
func languageFlags(pkg *packages.Package) []string {
	if v := pkg.Types.GoVersion(); v != "" && version.Compare(v, "go1.22") < 0 {
		return []string{"-gcflags=-lang=go1.21"}
	}
	return nil
}

// writeInstrumented writes the instrumented files under names that keep their
// order and carry no _GOOS, _GOARCH or _test suffix.
func writeInstrumented(dir string, files []string) ([]string, error) {
	var paths []string
	for i, code := range files {
		path := filepath.Join(dir, fmt.Sprintf("instrumented_%04d.go", i))
		if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func pathBase(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// findAlloyRoot locates the root directory of the alloy module.
// It walks up from the current working directory looking for a go.mod
// file that declares the module as github.com/anicoll/alloy.
func findAlloyRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}

	for {
		goModPath := filepath.Join(dir, "go.mod")
		data, err := os.ReadFile(goModPath)
		if err == nil {
			// Check if this go.mod declares the alloy module.
			if strings.Contains(string(data), "module github.com/anicoll/alloy") {
				return dir, nil
			}
		}

		// Move to parent directory.
		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached filesystem root without finding alloy module.
			return "", fmt.Errorf("could not find alloy module root")
		}
		dir = parent
	}
}

func executeTarget(dir string, patterns []string, timeout time.Duration) *targetExecution {
	r := runBounded(dir, timeout, "go", append([]string{"run"}, patterns...)...)
	res := &targetExecution{Output: strings.TrimSpace(string(r.Output)), Completed: r.Completed(), TimedOut: r.TimedOut}
	if r.Err != nil {
		res.Error = r.Err.Error()
		var ee *exec.ExitError
		if errors.As(r.Err, &ee) && !r.TimedOut {
			res.ExitCode = ee.ExitCode()
		} else {
			res.ExitCode = -1
		}
	}
	if r.TimedOut {
		res.Error = fmt.Sprintf("timed out after %v and was killed (-timeout)", timeout)
	}
	return res
}

func timedOutNote(r procResult, d time.Duration) string {
	if r.TimedOut {
		return fmt.Sprintf(" (timed out after %v)", d)
	}
	return ""
}

func encodeOrErr(stdout *os.File, root string, v any, stderr *os.File, prefix string) int {
	if err := publish.JSON(stdout, v, root); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", prefix, err)
		return 1
	}
	return 0
}

func renderShadow(stdout *os.File, out shadowOutput) {
	rep := out.ShadowReport
	fmt.Fprintln(stdout, "ALLOY SHADOW RECLAMATION")
	fmt.Fprintln(stdout, "mode: logical shadow only; physical deallocation disabled (stock Go GC retained)")
	fmt.Fprintf(stdout, "sound=%v complete=%v%s steps=%d\n", rep.Sound, rep.Complete, shadowCompleteNote(rep.Complete), rep.Steps)
	for _, ev := range rep.Events {
		fmt.Fprintf(stdout, "event #%d G%d %s #%d generation %d %s %s\n",
			ev.Seq, ev.Goroutine, ev.Kind, ev.ObjectID, ev.Generation, ev.Pos, ev.Detail)
	}
	for _, v := range rep.Violations {
		fmt.Fprintf(stdout, "\nALLOY LIFETIME VIOLATION\ncode: %s\n%s\n", v.Code, v.Message)
		if v.AllocationPos != "" {
			fmt.Fprintf(stdout, "allocation: %s\n", v.AllocationPos)
		}
		if v.ReleasePos != "" {
			fmt.Fprintf(stdout, "predicted release: %s\n", v.ReleasePos)
		}
		if v.AccessPos != "" {
			fmt.Fprintf(stdout, "access: %s\n", v.AccessPos)
		}
		if v.Hint != "" {
			fmt.Fprintf(stdout, "hint: %s\n", v.Hint)
		}
	}
	for _, u := range rep.Unsupported {
		fmt.Fprintf(stdout, "unsupported: %s\n", u)
	}
	for _, g := range rep.Gaps {
		fmt.Fprintf(stdout, "coverage gap: %s\n", g)
	}
	if out.TargetExecution != nil {
		te := out.TargetExecution
		fmt.Fprintf(stdout, "\ntarget execution: exit=%d\n", te.ExitCode)
		if te.Error != "" {
			fmt.Fprintf(stdout, "target error: %s\n", te.Error)
		}
		if te.Output != "" {
			fmt.Fprintf(stdout, "%s\n", te.Output)
		}
	}
}

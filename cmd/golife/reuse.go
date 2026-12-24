package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/slotgen"
	"go/token"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/ownership/decisions"
	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/reuse"
)

var typedSeeds = []string{reuse.SeedForceLifetime, reuse.SeedNoFieldClear, reuse.SeedNoReset, reuse.SeedNoBufferClear, reuse.SeedUncapped, reuse.SeedKeepNilChecked, reuse.SeedReuseEmpty}

// reuseSite is a transformation site plus the analyser's own verdict, kept
// separate: the transformer proves its own conditions, and the analyser's
// classification shows how much of the opportunity the analyser itself sees.
type reuseSite struct {
	reuse.Site
	// Conditional is true when the rewrite relies on a trusted assumption.
	Conditional      bool     `json:"conditional"`
	AnalyserDecision string   `json:"analyser_decision,omitempty"`
	AnalyserReasons  []string `json:"analyser_reasons,omitempty"`
}

type reuseOutput struct {
	Transformed int `json:"transformed"`
	Rejected    int `json:"rejected"`
	// Conditional counts transformed sites that rely on a trusted
	// assumption (named per site in assumption).
	Conditional int         `json:"conditional"`
	Sites       []reuseSite `json:"sites"`
	Overlay     string      `json:"overlay,omitempty"`
	Engine      string      `json:"engine"`
	// Compiled says whether the rewritten source, test packages included,
	// compiles: "ok", "failed", "incomplete" (the same build step fails
	// without the rewrite, so nothing can be attributed to it) or "not_run"
	// (nothing was rewritten).
	// Transformed counts rewritten sites only; it promises no build.
	Compiled     string `json:"compiled"`
	CompileError string `json:"compile_error,omitempty"`
	// Slots says that slot reuse is switched off or, for verification, on.
	// Present with -slots only.
	Slots *slotgen.Switch `json:"slots,omitempty"`
	// Seeded says what a fault in the analysis (flow.AnalysisFaults) met and
	// changed. Present with such a -fault-seed only.
	Seeded *seededFault `json:"seeded_fault,omitempty"`
}

// runReuse implements `golife reuse`: the restricted automatic
// transformation experiment (issue #20 §6).
func runReuse(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("reuse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	out := fs.String("out", "", "write rewritten files and a go build -overlay file to this directory")
	maxRetain := fs.Int("max-retain", reuse.DefaultMaxRetain, "largest buffer length served from reused storage")
	regions := fs.Bool("regions", false, "let eligible pointer-free iteration cohorts share one per-iteration slab (golife regions)")
	growth := fs.Bool("growth", false, "also reuse growth buffers: a `var buf []byte` in a loop body only grown by append becomes one buffer retained across iterations (golife appends decides lifetime in plan mode)")
	slots := fs.Bool("slots", false, "SWITCHED OFF, declines every site as strategy_disabled (docs/research/171): reuse the previous storage of a container slot when a fresh make([]byte, n) replaces it")
	typed := fs.Bool("typed", false, "also reuse typed allocations: a struct (&T{}, new(T), var x T) or make([]T, n) of a pointer-containing T in a loop body is reset by assignment instead of reallocated (golife reclaim's typed plans decide eligibility; plan engine only)")
	typedSeed := fs.String("typed-seed", "", "VERIFICATION ONLY: inject one deliberate fault into the typed rewrite so differential execution can show it is detected ("+strings.Join(typedSeeds, ", ")+"); implies -typed")
	faultSeed := fs.String("fault-seed", "", "VERIFICATION ONLY: inject one deliberate fault into the byte-buffer, region, growth, slot or typed rewrite, or into a trusted assumption, so differential execution can show it is detected ("+strings.Join(slices.Concat(reuse.FaultSeeds, flow.AnalysisFaults), ", ")+")")
	var stackFilter bool
	fs.BoolVar(&stackFilter, "stack-filter", true, "skip allocations the stock compiler already keeps off the heap, in every pass (runs go build -gcflags=-m); false transforms them too")
	fs.BoolVar(&stackFilter, "typed-escape", true, "deprecated alias for -stack-filter")
	decisionsOut := fs.String("decisions", "", "write one JSON object per allocation, strategy and operation to this file: the shared ownership decision with its obligations and blockers (issue #171); it changes nothing else")
	trustDecoders := fs.Bool("trust-decoders", false, "accept a record passed as the destination of a standard-library decoder (encoding/json, xml, gob) on the observed no-retain behaviour (an assumption, reported per site); needed for decode loops")
	trustIO := fs.Bool("trust-io-contract", false, "accept buffers passed to Read/Write methods on the documented io no-retain contract (an assumption, reported per site)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife reuse: -format must be text or json, got %q\n", *format)
		return 2
	}
	patterns := fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	// One resolved directory for the load and the compile check: the overlay
	// is keyed on the loaded paths, and Go silently ignores an overlay whose
	// paths differ from the ones it sees, as through a symlinked directory.
	spelled, err := filepath.Abs(*dir)
	var root string
	if err == nil {
		root, err = filepath.EvalSymlinks(spelled)
	}
	if err != nil {
		fmt.Fprintf(stderr, "golife reuse: -dir: %v\n", err)
		return 1
	}
	opts := load.Options{Patterns: patterns, Dir: root}
	if strings.Contains(*faultSeed, "=") {
		if _, err := flow.ParseFault(*faultSeed); err != nil {
			fmt.Fprintf(stderr, "golife reuse: -fault-seed: %v\n", err)
			return 2
		}
		opts.Fault = *faultSeed
	}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife reuse: %v\n", err)
		return 1
	}
	if *typedSeed != "" {
		ok := false
		for _, sd := range typedSeeds {
			ok = ok || sd == *typedSeed
		}
		if !ok {
			fmt.Fprintf(stderr, "golife reuse: -typed-seed must be one of %s, got %q\n", strings.Join(typedSeeds, ", "), *typedSeed)
			return 2
		}
		*typed = true
	}
	if *faultSeed != "" {
		ok := false
		for _, sd := range reuse.FaultSeeds {
			ok = ok || sd == *faultSeed
		}
		if !ok && opts.Fault == "" {
			fmt.Fprintf(stderr, "golife reuse: -fault-seed must be one of %s, got %q\n", strings.Join(slices.Concat(reuse.FaultSeeds, flow.AnalysisFaults), ", "), *faultSeed)
			return 2
		}
		need := map[string]struct {
			on   bool
			flag string
		}{
			reuse.FaultRegionOverlap:       {*regions, "-regions"},
			reuse.FaultGrowthNoReset:       {*growth, "-growth"},
			reuse.FaultForceSlot:           {*slots, "-slots"},
			reuse.FaultForceGrowth:         {*growth, "-growth"},
			reuse.FaultForceRegion:         {*regions, "-regions"},
			reuse.FaultForceFields:         {*typed, "-typed"},
			reuse.FaultTrustIOImplementers: {*trustIO, "-trust-io-contract"},
			reuse.FaultTrustCustomDecoder:  {*typed && *trustDecoders, "-typed -trust-decoders"},
		}
		if n, ok := need[*faultSeed]; ok && !n.on {
			fmt.Fprintf(stderr, "golife reuse: -fault-seed=%s has no effect without %s\n", *faultSeed, n.flag)
			return 2
		}
		fmt.Fprintf(stderr, "golife reuse: VERIFICATION ONLY: fault %s is seeded; the rewritten program is wrong on purpose\n", *faultSeed)
	}
	var accept []string
	if *trustIO {
		accept = append(accept, "io_no_retain")
	}
	if *trustDecoders {
		accept = append(accept, "decoder_no_retain")
	}
	// One shared analysis context and one lifetime report for the
	// whole invocation: plans, strategy analyses and the analyser
	// verdict map all derive from them, so the model checker runs
	// once, not once per consumer (#118 B6).
	ctx := analysis.Build(prog)
	if err := ctx.Graph.FaultApplies(); err != nil {
		fmt.Fprintf(stderr, "golife reuse: -fault-seed=%s: %v\n", *faultSeed, err)
		return 2
	}
	base := reuse.Options{MaxRetain: *maxRetain, TrustIOContract: *trustIO, AcceptAssumptions: accept, Growth: *growth}
	if stackFilter {
		// RT-003: every pass declines an allocation the stock compiler keeps
		// off the heap, not only -typed.
		heap, err := coverage.CompilerHeapPositions(prog)
		if err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
		base.StackAllocated = func(from, to token.Position) bool {
			for _, h := range heap {
				if h.File != from.Filename || h.Line < from.Line || h.Line > to.Line {
					continue
				}
				if h.Line == from.Line && h.Col < from.Column || h.Line == to.Line && h.Col > to.Column {
					continue
				}
				return false
			}
			return true
		}
	}
	// The plan engine is the only eligibility authority (#118: the
	// legacy built-in escape rules were compared on the corpus and
	// removed). Plans derive from the one lifetime report of ctx.
	optionsFor := func(ctx *analysis.Context, rep *lifetime.Report) reuse.Options {
		o := base
		if *regions {
			o.Regions = region.AnalyseWith(ctx, toolVersion)
		}
		o.Plans = reclaim.BuildFrom(rep, ctx, toolVersion)
		o.FaultSeed = *faultSeed
		if *growth {
			o.Appends = appendgen.AnalyseWith(ctx, toolVersion)
		}
		if *slots {
			o.Slots = slotgen.ForCommand(ctx, toolVersion)
		}
		if *typed {
			o.Typed = o.Plans
			o.TypedSeed = *typedSeed
		}
		return o
	}
	lifetimeRep := lifetime.AnalyseWith(ctx, toolVersion)
	planOpts := optionsFor(ctx, lifetimeRep)
	if *slots {
		fmt.Fprintf(stderr, "golife reuse: %s\n", planOpts.Slots.Switch)
	}
	res, err := reuse.Transform(prog.Packages, planOpts)
	if err != nil {
		fmt.Fprintf(stderr, "golife reuse: %v\n", err)
		return 1
	}
	var seeded *seededFault
	if opts.Fault != "" {
		// The same options, with the label of the seed, over an analysis without it.
		plain, err := unseeded(prog)
		if err != nil {
			fmt.Fprintf(stderr, "golife reuse: -fault-seed=%s: %v\n", *faultSeed, err)
			return 1
		}
		plainOpts := optionsFor(plain, lifetime.AnalyseWith(plain, toolVersion))
		without, err := reuse.Transform(plain.Prog.Packages, plainOpts)
		var changed string
		if err == nil {
			changed, err = changedBy(res, without, func() (x, y []ownership.Record, err error) {
				if x, err = decisions.Build(decisions.Input{Ctx: ctx, Options: planOpts}); err == nil {
					y, err = decisions.Build(decisions.Input{Ctx: plain, Options: plainOpts})
				}
				return x, y, err
			})
		}
		if err != nil {
			fmt.Fprintf(stderr, "golife reuse: -fault-seed=%s: the run without the seed: %v\n", *faultSeed, err)
			return 1
		}
		seeded = &seededFault{Fault: *faultSeed, Functions: ctx.Graph.FaultFunctions(), HiddenValues: ctx.Graph.FaultHidden(), Changed: changed}
	}
	if *decisionsOut != "" {
		if err := writeDecisions(*decisionsOut, ctx, planOpts, decisionFlags(fs)); err != nil {
			fmt.Fprintf(stderr, "golife reuse: -decisions: %v\n", err)
			return 1
		}
	}

	// The analyser's verdict per allocation site, for comparison:
	// the same report the plans were derived from, not a second run.
	verdict := map[string]lifetime.SiteReport{}
	for _, s := range lifetimeRep.Sites {
		verdict[s.Position] = s
	}
	rep := reuseOutput{Engine: "plan", Compiled: "not_run", Seeded: seeded}
	if *slots {
		rep.Slots = planOpts.Slots.Switch
	}
	for _, s := range res.Sites {
		rs := reuseSite{Site: s}
		if v, ok := verdict[s.Position]; ok {
			rs.AnalyserDecision = v.Decision
			for _, r := range v.Reasons {
				rs.AnalyserReasons = append(rs.AnalyserReasons, r.Code)
			}
		}
		if s.Transformed {
			rep.Transformed++
			if s.Assumption != "" {
				rs.Conditional = true
				rep.Conditional++
			}
		} else {
			rep.Rejected++
		}
		rep.Sites = append(rep.Sites, rs)
	}

	if len(res.Files) > 0 {
		// Without -out the overlay only serves the compile check.
		outDir := *out
		if outDir == "" {
			tmp, err := os.MkdirTemp("", "golife-reuse-")
			if err != nil {
				fmt.Fprintf(stderr, "golife reuse: %v\n", err)
				return 1
			}
			defer os.RemoveAll(tmp)
			outDir = tmp
		}
		overlay, err := writeOverlay(outDir, res.Files, root, spelled)
		if err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
		if *out != "" {
			rep.Overlay = overlay
		}
		rep.Compiled = "ok"
		rep.Compiled, rep.CompileError = compileOverlay(root, overlay, opts.BuildFlags, buildPatterns(prog, patterns), patterns)
	}
	code := 0
	switch rep.Compiled {
	case "failed":
		fmt.Fprintf(stderr, "golife reuse: the rewritten source does not compile:\n%s\n", rep.CompileError)
		code = 1
	case "incomplete":
		fmt.Fprintf(stderr, "golife reuse: verification is incomplete, the package already fails to build without the rewrite:\n%s\n", rep.CompileError)
		code = 1
	}

	if *format == "json" {
		if err := publish.JSON(stdout, rep, prog.ModuleRoot()); err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
		return code
	}
	fmt.Fprintf(stdout, "golife reuse: %d transformed (%d conditional on trusted assumptions), %d rejected (stock garbage collector retained; no memory is freed)\n", rep.Transformed, rep.Conditional, rep.Rejected)
	if seeded != nil {
		fmt.Fprintf(stdout, "SEEDED FAULT, for verification only: %s; %s\n", faultText(seeded.Fault, ctx.Graph), changedText[seeded.Changed])
	}
	for _, s := range rep.Sites {
		state := "REJECTED   "
		note := s.Reason
		if s.Transformed {
			state = "TRANSFORMED"
			if rep.Compiled != "ok" {
				state = "REWRITTEN  "
			}
			note = "buffer reused across iterations"
			if s.Kind == "slot" {
				note = "slot value reuses the previous entry's storage (bounded, zeroed unless overwritten)"
			}
			if s.Kind == "growth" {
				note = "growth buffer retained across iterations (reset each iteration, dropped above the retention bound)"
			}
			if s.Region != "" {
				note = "carved from the per-iteration slab of region " + s.Region
			}
			if s.ClearElided {
				note += "; zeroing elided (fully overwritten by the next copy)"
			}
			if s.Assumption != "" {
				note += "; ASSUMES " + s.Assumption
			}
		}
		fmt.Fprintf(stdout, "%s %s in %s (%s): %s\n", state, s.Position, s.Function, s.Var, note)
		if s.AnalyserDecision != "" {
			fmt.Fprintf(stdout, "            analyser: %s %s\n", s.AnalyserDecision, strings.Join(s.AnalyserReasons, ", "))
		}
	}
	if rep.Overlay != "" {
		fmt.Fprintf(stdout, "overlay: %s  (go build -overlay %s)\n", rep.Overlay, rep.Overlay)
	}
	switch rep.Compiled {
	case "ok":
		fmt.Fprintln(stdout, "compiled: ok (rewritten packages and their tests; nothing was executed, behaviour is not verified)")
	case "failed":
		fmt.Fprintln(stdout, "compiled: FAILED (see stderr)")
	case "incomplete":
		fmt.Fprintln(stdout, "compiled: INCOMPLETE (already fails to build without the rewrite; see stderr)")
	default:
		fmt.Fprintln(stdout, "compiled: not run (nothing was rewritten)")
	}
	return code
}

// writeDecisions writes the ownership decision records of this invocation.
func writeDecisions(path string, ctx *analysis.Context, opts reuse.Options, flags []string) error {
	recs, err := decisions.Build(decisions.Input{Ctx: ctx, Options: opts, Revision: analyserRevision(), Flags: flags})
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(decisions.Write(f, recs), f.Close())
}

// decisionFlags lists the flags that can change a decision.
func decisionFlags(fs *flag.FlagSet) []string {
	var out []string
	for _, name := range []string{"growth", "regions", "slots", "typed", "typed-seed", "fault-seed", "trust-decoders", "trust-io-contract", "stack-filter", "max-retain", "tags"} {
		if f := fs.Lookup(name); f.Value.String() != f.DefValue || name == "stack-filter" {
			out = append(out, "-"+name+"="+f.Value.String())
		}
	}
	if sw := slotgen.CurrentSwitch(); sw.State == slotgen.StateUnsafe && fs.Lookup("slots").Value.String() == "true" {
		out = append(out, sw.Reason)
	}
	return out
}

// analyserRevision is the commit this binary was built from, with "+dirty"
// when the tree had other changes, or "unknown".
func analyserRevision() string {
	rev, dirty := "unknown", ""
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch {
			case s.Key == "vcs.revision":
				rev = s.Value
			case s.Key == "vcs.modified" && s.Value == "true":
				dirty = "+dirty"
			}
		}
	}
	return rev + dirty
}

// writeOverlay writes the rewritten files and a go -overlay file to dir and
// returns the overlay file's path. files are keyed below root, the resolved
// form of spelled. Go matches overlay paths as text, so when the two differ
// each file is also listed as spelled: a build run from either directory
// then applies the rewrite instead of silently ignoring it.
func writeOverlay(dir string, files map[string][]byte, root, spelled string) (string, error) {
	overlay := map[string]map[string]string{"Replace": {}}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for i, p := range paths {
		// The leading underscore keeps the go tool from reading the file as
		// part of a package when the output directory is inside the module.
		dst := filepath.Join(abs, fmt.Sprintf("_%d_%s", i, filepath.Base(p)))
		if err := os.WriteFile(dst, files[p], 0o644); err != nil {
			return "", err
		}
		overlay["Replace"][p] = dst
		if root == spelled {
			continue
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return "", err
		}
		// Only a path that names the same file: ".." does not commute with
		// symlinks, and a wrong key would add a file to another directory.
		alias := filepath.Join(spelled, rel)
		if real, err := filepath.EvalSymlinks(alias); err == nil && real == p {
			overlay["Replace"][alias] = dst
		}
	}
	data, err := json.MarshalIndent(overlay, "", "  ")
	if err != nil {
		return "", err
	}
	name := filepath.Join(abs, "overlay.json")
	return name, os.WriteFile(name, append(data, '\n'), 0o644)
}

// buildPatterns are the arguments for go build, which rejects a package made
// of test files only: then the other loaded packages are named instead.
func buildPatterns(prog *load.Program, patterns []string) []string {
	var paths []string
	testOnly := false
	for _, p := range prog.Packages {
		if len(p.GoFiles) == 0 {
			testOnly = true
			continue
		}
		paths = append(paths, p.PkgPath)
	}
	if testOnly {
		return paths
	}
	return patterns
}

// compileOverlay compiles the packages, and their test binaries, with the
// overlay applied. Nothing is run. It returns "ok", or "failed" or
// "incomplete" with what the go tool reported; a failing step is incomplete
// when it also fails without the overlay.
func compileOverlay(dir, overlay string, buildFlags, buildPkgs, testPkgs []string) (status, msg string) {
	for _, step := range []struct {
		verb, pkgs []string
	}{{[]string{"build"}, buildPkgs}, {[]string{"test", "-c"}, testPkgs}} {
		run := func(extra ...string) string {
			args := append(append([]string{}, step.verb...), "-o", os.DevNull)
			args = append(append(append(args, extra...), buildFlags...), step.pkgs...)
			r := runBounded(dir, buildStepTimeout, "go", args...)
			name := "go " + strings.Join(step.verb, " ")
			if r.TimedOut {
				return fmt.Sprintf("%s timed out after %v", name, buildStepTimeout)
			}
			if r.Err != nil {
				return fmt.Sprintf("%s: %v\n%s", name, r.Err, r.Output)
			}
			return ""
		}
		if got := run("-overlay=" + overlay); got != "" {
			if stock := run(); stock != "" {
				return "incomplete", stock
			}
			return "failed", got
		}
	}
	return "ok", ""
}

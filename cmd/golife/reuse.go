package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/slotgen"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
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
	// Comparison is set with -engine=compare: how the plan-driven backend
	// differs from the legacy self-contained transformer.
	Comparison *reuseComparison `json:"comparison,omitempty"`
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
	engine := fs.String("engine", "plan", "lifetime eligibility source: plan (analyser reclamation plans), legacy (built-in escape rules), or compare (transform with plan, report differences against legacy)")
	regions := fs.Bool("regions", false, "let eligible pointer-free iteration cohorts share one per-iteration slab (golife regions)")
	growth := fs.Bool("growth", false, "also reuse growth buffers: a `var buf []byte` in a loop body only grown by append becomes one buffer retained across iterations (golife appends decides lifetime in plan mode)")
	slots := fs.Bool("slots", false, "also reuse the previous storage of a container slot when a fresh make([]byte, n) replaces it (golife slots decides eligibility; plan engine only)")
	typed := fs.Bool("typed", false, "also reuse typed allocations: a struct (&T{}, new(T), var x T) or make([]T, n) of a pointer-containing T in a loop body is reset by assignment instead of reallocated (golife reclaim's typed plans decide eligibility; plan engine only)")
	typedSeed := fs.String("typed-seed", "", "VERIFICATION ONLY: inject one deliberate fault into the typed rewrite so differential execution can show it is detected ("+strings.Join(typedSeeds, ", ")+"); implies -typed")
	typedEscape := fs.Bool("typed-escape", true, "skip allocations the stock compiler already keeps off the heap, in every pass (runs go build -gcflags=-m); false transforms them too")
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
	opts := load.Options{Patterns: patterns, Dir: *dir}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife reuse: %v\n", err)
		return 1
	}
	if *slots && *engine == "legacy" {
		fmt.Fprintln(stderr, "golife reuse: -slots needs the slot analysis, so it cannot be used with -engine=legacy")
		return 2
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
	if *typed && *engine == "legacy" {
		fmt.Fprintln(stderr, "golife reuse: -typed needs the typed reclamation plans, so it cannot be used with -engine=legacy")
		return 2
	}
	if *engine != "plan" && *engine != "legacy" && *engine != "compare" {
		fmt.Fprintf(stderr, "golife reuse: -engine must be plan, legacy or compare, got %q\n", *engine)
		return 2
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
	lifetimeRep := lifetime.AnalyseWith(ctx, toolVersion)
	base := reuse.Options{MaxRetain: *maxRetain, TrustIOContract: *trustIO, AcceptAssumptions: accept}
	if *regions {
		base.Regions = region.AnalyseWith(ctx, toolVersion)
	}
	base.Growth = *growth
	if *typedEscape {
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
	var res, legacy *reuse.Result
	if *engine != "plan" {
		legacy, err = reuse.Transform(prog.Packages, base)
		if err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
		res = legacy
	}
	if *engine != "legacy" {
		planOpts := base
		planOpts.Plans = reclaim.BuildFrom(lifetimeRep, ctx, toolVersion)
		if *growth {
			planOpts.Appends = appendgen.AnalyseWith(ctx, toolVersion)
		}
		if *slots {
			planOpts.Slots = slotgen.AnalyseWith(ctx, toolVersion)
		}
		if *typed {
			planOpts.Typed = planOpts.Plans
			planOpts.TypedSeed = *typedSeed
		}
		res, err = reuse.Transform(prog.Packages, planOpts)
		if err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
	}

	// The analyser's verdict per allocation site, for comparison:
	// the same report the plans were derived from, not a second run.
	verdict := map[string]lifetime.SiteReport{}
	for _, s := range lifetimeRep.Sites {
		verdict[s.Position] = s
	}
	rep := reuseOutput{Engine: *engine}
	if *engine == "compare" {
		rep.Comparison = compareEngines(res, legacy)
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

	if *out != "" && len(res.Files) > 0 {
		overlay := map[string]map[string]string{"Replace": {}}
		paths := make([]string, 0, len(res.Files))
		for p := range res.Files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		if err := os.MkdirAll(*out, 0o755); err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
		abs, _ := filepath.Abs(*out)
		for i, p := range paths {
			dst := filepath.Join(abs, fmt.Sprintf("%d_%s", i, filepath.Base(p)))
			if err := os.WriteFile(dst, res.Files[p], 0o644); err != nil {
				fmt.Fprintf(stderr, "golife reuse: %v\n", err)
				return 1
			}
			overlay["Replace"][p] = dst
		}
		data, _ := json.MarshalIndent(overlay, "", "  ")
		rep.Overlay = filepath.Join(abs, "overlay.json")
		if err := os.WriteFile(rep.Overlay, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
	}

	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "golife reuse: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "golife reuse: %d transformed (%d conditional on trusted assumptions), %d rejected (stock garbage collector retained; no memory is freed)\n", rep.Transformed, rep.Conditional, rep.Rejected)
	for _, s := range rep.Sites {
		state := "REJECTED   "
		note := s.Reason
		if s.Transformed {
			state = "TRANSFORMED"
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
	if c := rep.Comparison; c != nil {
		fmt.Fprintf(stdout, "\ncomparison with the legacy transformer: %d agree, %d gained, %d lost\n", c.Agree, len(c.Gained), len(c.Lost))
		for _, g := range c.Gained {
			fmt.Fprintf(stdout, "  gained  %s\n", g)
		}
		for _, l := range c.Lost {
			fmt.Fprintf(stdout, "  lost    %s\n", l)
		}
	}
	if rep.Overlay != "" {
		fmt.Fprintf(stdout, "overlay: %s  (go build -overlay %s)\n", rep.Overlay, rep.Overlay)
	}
	return 0
}

// reuseComparison lists sites where the plan engine and the legacy engine
// disagree, keyed by "position (reason)".
type reuseComparison struct {
	Agree  int      `json:"agree"`
	Gained []string `json:"gained,omitempty"` // plan transforms, legacy rejects
	Lost   []string `json:"lost,omitempty"`   // legacy transforms, plan declines
}

func compareEngines(plan, legacy *reuse.Result) *reuseComparison {
	byPos := map[string]reuse.Site{}
	for _, s := range legacy.Sites {
		byPos[s.Position] = s
	}
	c := &reuseComparison{}
	for _, p := range plan.Sites {
		l, ok := byPos[p.Position]
		switch {
		case !ok || p.Transformed == l.Transformed:
			c.Agree++
		case p.Transformed:
			c.Gained = append(c.Gained, fmt.Sprintf("%s (legacy: %s)", p.Position, l.Reason))
		default:
			c.Lost = append(c.Lost, fmt.Sprintf("%s (plan: %s)", p.Position, p.Reason))
		}
	}
	return c
}

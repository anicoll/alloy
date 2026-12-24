// Command alloy packages the existing golife reuse optimisations as an
// opt-in preview/build/test wrapper around the stock Go toolchain
// (issue #131).
//
//	alloy analyse [-format=json|text] [-tags=a,b] [-dir=d]
//	              [-typed] [-growth] [-slots] [-regions]
//	              [-trust-io-contract] [-trust-decoders] [patterns...]
//	alloy diff    [same flags] [patterns...]
//	alloy build   [-optimise] [alloy flags] [--] [go build args...]
//	alloy test    [-optimise] [alloy flags] [--] [go test args...]
//	alloy suggest [-profile=mem.prof] [-rank=bytes|objects] [-top=N]
//	              [-format=json|text] [alloy flags] [patterns...]
//	alloy explain [-site=<id>] [-profile=mem.prof] [alloy flags] [patterns...]
//	alloy version
//
// analyse and diff never edit the working tree: they show the proposed
// source changes (unified diffs), exact site IDs, assumptions and decline
// reasons. build and test apply the rewrites only through a temporary
// -overlay when -optimise is given explicitly; without it they are stock
// `go build` / `go test` passthroughs. cmd/golife remains the research
// analyser.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/slotgen"
)

const toolVersion = "0.1.0-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr *os.File) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version", "-version", "--version":
		fmt.Fprintf(stdout, "alloy %s\n", toolVersion)
		return 0
	case "help", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "analyse", "analyze":
		return runPreview(ctx, args[0], args[1:], stdout, stderr, false)
	case "diff":
		return runPreview(ctx, args[0], args[1:], stdout, stderr, true)
	case "build":
		return runBuildTest(ctx, "build", args[1:], stdout, stderr)
	case "test":
		return runBuildTest(ctx, "test", args[1:], stdout, stderr)
	case "suggest":
		return runSuggestExplain(ctx, "suggest", args[1:], stdout, stderr)
	case "explain":
		return runSuggestExplain(ctx, "explain", args[1:], stdout, stderr)
	case "reuse-check":
		return runReuseCheck(ctx, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "alloy: unknown command %q\n", args[0])
		return 2
	}
}

const usage = `usage: alloy <analyse|diff|build|test|suggest|explain|reuse-check|version> [options] [args...]

  analyse [-format=json|text] [-tags=a,b] [-dir=d] [strategy flags] [patterns...]
          Preview proposed rewrites (unified diffs, site IDs, assumptions,
          decline reasons). Never edits the working tree.
  diff    [same flags as analyse]
          Print only the proposed unified diffs.
  build   [-optimise] [alloy flags] [--] [go build args...]
  test    [-optimise] [alloy flags] [--] [go test args...]
          Without -optimise: stock go build/test passthrough.
          With -optimise: apply eligible rewrites via a temporary
          -overlay owned by alloy, after fingerprint matching.
          A user -overlay is always rejected (alloy manages its own).
  suggest [-profile=mem.prof] [-rank=bytes|objects] [-top=N]
          [-format=json|text] [alloy flags] [patterns...]
          Rank heap sites by observed allocation cost (or statically,
          without a profile) with eligibility, obligations and previews.
          Read-only; a profile never grants eligibility.
  explain [-site=<exact site ID or position>] [-profile=mem.prof]
          [alloy flags] [patterns...]
          Explain one site in detail. The selector may also be the last
          argument after the patterns. Ambiguous selectors fail closed.
  reuse-check [-format=json|text] [-tags=a,b] [-dir=d] [-possible] [patterns...]
          Report memory that is still used after it went back to a sync.Pool
          or its buffer was truncated for reuse. Read-only, needs no profile.
          Exits with 1 if a finding is definite. -possible also shows the
          uncertain ones, most of which are false (docs/alloy-reuse-check.md).

Strategy flags (opt-in, off by default; byte-buffer reuse is the base):
  -typed            typed record/slice reuse (plan engine only)
  -growth           growth-buffer reuse
  -slots            slot-storage reuse: switched off, every site declines as
                    strategy_disabled (docs/research/171)
  -regions          region slab reuse
  -max-retain=N     largest retained buffer length (default 1 MiB)
  -trust-io-contract  accept the documented io no-retain contract at plan
                      eligibility (an assumption, reported per site; the
                      loop re-entry proof still runs and may decline)
  -trust-decoders     accept the stdlib decoder no-retain assumption
                      (an assumption, reported per site)

Other flags:
  -tags=a,b   build tags for both analysis and the go tool invocation
  -dir=d      directory of the module to analyse (default: working dir)
  -format     analyse/diff/suggest/explain only: text (default) or json
  -profile=p  suggest/explain only: Go allocation (pprof) profile with
              alloc_space and alloc_objects sample types
  -rank=r     suggest/explain only: bytes, objects, or static (default:
              bytes with a profile, static without)
  -top=N      suggest only: keep the top N suggestions (0 = all)
  -site=id    explain only: exact site ID or position to explain

See docs/alloy-cli.md for supported go build/test flags.
`

// optFlags are the alloy-level flags shared by every subcommand.
type optFlags struct {
	Format        string
	Tags          string
	Dir           string
	MaxRetain     int
	Optimise      bool
	Typed         bool
	Growth        bool
	Slots         bool
	Regions       bool
	TrustIO       bool
	TrustDecoders bool
	// suggest/explain only (#132).
	Profile string
	Rank    string
	Site    string
	Top     int
}

// suggestFlagsUsed reports whether any suggest/explain-only flag was set,
// so analyse/diff/build/test can reject them instead of dropping them.
func (f *optFlags) suggestFlagsUsed() bool {
	return f.Profile != "" || f.Rank != "" || f.Site != "" || f.Top != 0
}

func newOptFlags() *optFlags {
	return &optFlags{Format: "text", MaxRetain: 1 << 20}
}

var boolFlagNames = map[string]bool{
	"optimise": true, "optimize": true, "typed": true, "growth": true,
	"slots": true, "regions": true, "trust-io-contract": true,
	"trust-decoders": true, "help": true, "h": true,
}

var valueFlagNames = map[string]bool{
	"format": true, "tags": true, "dir": true, "max-retain": true,
	"profile": true, "rank": true, "site": true, "top": true,
}

// splitFlag splits "-name=value", "--name value" style tokens. It returns
// the bare name and ok=false when tok is not a flag token.
func splitFlag(tok string) (name, val string, hasEq, ok bool) {
	if len(tok) < 2 || tok[0] != '-' {
		return "", "", false, false
	}
	s := tok[1:]
	if strings.HasPrefix(s, "-") {
		s = s[1:]
	}
	if s == "" {
		return "", "", false, false
	}
	if i := strings.IndexByte(s, '='); i >= 0 {
		return s[:i], s[i+1:], true, true
	}
	return s, "", false, true
}

// scanAlloyFlags consumes alloy's own flags from the front of args and
// returns the remainder. Parsing stops at the first token that is not a
// known alloy flag, and everything after a bare "--" is remainder. This
// lets `alloy build -optimise -o out ./...` hand "-o ..." to the go tool
// without a shell and without alloy having to know go's flag set here
// (validated later by parseGoArgs).
func scanAlloyFlags(f *optFlags, args []string) ([]string, error) {
	i := 0
	for i < len(args) {
		tok := args[i]
		if tok == "--" {
			return args[i+1:], nil
		}
		name, val, hasEq, isFlag := splitFlag(tok)
		if !isFlag {
			break
		}
		if boolFlagNames[name] {
			b := true
			if hasEq {
				switch strings.ToLower(val) {
				case "true", "1":
				case "false", "0":
					b = false
				default:
					return nil, fmt.Errorf("-%s: invalid boolean value %q", name, val)
				}
			}
			setBoolFlag(f, name, b)
			i++
			continue
		}
		if valueFlagNames[name] {
			if !hasEq {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("-%s requires a value", name)
				}
				val = args[i+1]
				i += 2
			} else {
				i++
			}
			if err := setValueFlag(f, name, val); err != nil {
				return nil, err
			}
			continue
		}
		break // not an alloy flag: the rest belongs to the go tool
	}
	return args[i:], nil
}

func setBoolFlag(f *optFlags, name string, b bool) {
	switch name {
	case "optimise", "optimize":
		f.Optimise = b
	case "typed":
		f.Typed = b
	case "growth":
		f.Growth = b
	case "slots":
		f.Slots = b
	case "regions":
		f.Regions = b
	case "trust-io-contract":
		f.TrustIO = b
	case "trust-decoders":
		f.TrustDecoders = b
	}
}

func setValueFlag(f *optFlags, name, val string) error {
	switch name {
	case "format":
		f.Format = val
	case "tags":
		f.Tags = val
	case "dir":
		f.Dir = val
	case "max-retain":
		var n int
		if _, err := fmt.Sscanf(val, "%d", &n); err != nil || n <= 0 {
			return fmt.Errorf("-max-retain must be a positive integer, got %q", val)
		}
		f.MaxRetain = n
	case "profile":
		f.Profile = val
	case "rank":
		f.Rank = val
	case "site":
		f.Site = val
	case "top":
		n, err := strconv.Atoi(val)
		if err != nil || n < 0 {
			return fmt.Errorf("-top must be a non-negative integer, got %q", val)
		}
		f.Top = n
	}
	return nil
}

func (f *optFlags) buildFlags() []string {
	if f.Tags == "" {
		return nil
	}
	return []string{"-tags=" + f.Tags}
}

// strategies lists the enabled optimisation strategies for reporting.
func (f *optFlags) strategies() []string {
	s := []string{"byte-reuse(plan)"}
	if f.Typed {
		s = append(s, "typed")
	}
	if f.Growth {
		s = append(s, "growth")
	}
	if f.Slots {
		s = append(s, "slots")
	}
	if f.Regions {
		s = append(s, "regions")
	}
	return s
}

// assumptions lists the trusted assumptions accepted this run.
func (f *optFlags) assumptions() []string {
	var s []string
	if f.TrustIO {
		s = append(s, "io_no_retain")
	}
	if f.TrustDecoders {
		s = append(s, "decoder_no_retain")
	}
	return s
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// sortedKeys is a small helper kept deterministic for reports.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// JSON report shapes for analyse/diff.

type analyseReport struct {
	Tool        string         `json:"tool"`
	Version     string         `json:"version"`
	Fingerprint string         `json:"fingerprint"`
	Patterns    []string       `json:"patterns"`
	Strategies  []string       `json:"strategies"`
	Engine      string         `json:"engine"`
	Summary     previewSummary `json:"summary"`
	Sites       []previewSite  `json:"sites"`
	Files       []previewFile  `json:"files"`
	// Slots says that slot reuse is switched off or, for verification, on.
	Slots *slotgen.Switch `json:"slots,omitempty"`
}

type previewSummary struct {
	Proposed    int `json:"proposed"`
	Declined    int `json:"declined"`
	Conditional int `json:"conditional"`
	Files       int `json:"files_changed"`
}

type diffReport struct {
	Tool        string          `json:"tool"`
	Version     string          `json:"version"`
	Fingerprint string          `json:"fingerprint"`
	Patterns    []string        `json:"patterns"`
	Summary     previewSummary  `json:"summary"`
	Files       []previewFile   `json:"files"`
	Slots       *slotgen.Switch `json:"slots,omitempty"`
}

func runPreview(ctx context.Context, cmd string, args []string, stdout, stderr *os.File, diffOnly bool) int {
	_ = ctx
	f := newOptFlags()
	patterns, err := scanAlloyFlags(f, args)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 2
	}
	if f.Optimise {
		fmt.Fprintf(stderr, "alloy %s: -optimise is a build/test flag; analyse/diff never apply changes\n", cmd)
		return 2
	}
	if f.suggestFlagsUsed() {
		fmt.Fprintf(stderr, "alloy %s: -profile/-rank/-site/-top are suggest/explain flags\n", cmd)
		return 2
	}
	if f.Format != "text" && f.Format != "json" {
		fmt.Fprintf(stderr, "alloy %s: -format must be text or json, got %q\n", cmd, f.Format)
		return 2
	}
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	prev, err := buildPreview(f, patterns)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 1
	}
	prev.warn(cmd, stderr)
	if f.Format == "json" {
		root := prev.Prog.ModuleRoot()
		// Files are to be opened, from any directory.
		var paths []string
		for _, f := range prev.Files {
			paths = append(paths, f.Path)
		}
		if diffOnly {
			err = publish.JSON(stdout, diffReport{
				Tool: "alloy", Version: toolVersion, Fingerprint: prev.Fingerprint,
				Patterns: patterns, Summary: prev.summary(), Files: prev.Files, Slots: prev.slotSwitch(),
			}, root, paths...)
		} else {
			err = publish.JSON(stdout, analyseReport{
				Tool: "alloy", Version: toolVersion, Fingerprint: prev.Fingerprint,
				Patterns: patterns, Strategies: f.strategies(), Engine: "plan",
				Summary: prev.summary(), Sites: prev.Sites, Files: prev.Files, Slots: prev.slotSwitch(),
			}, root, paths...)
		}
		if err != nil {
			fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
			return 1
		}
		return 0
	}
	if diffOnly {
		writeDiffText(stdout, prev, patterns)
		return 0
	}
	writeAnalyseText(stdout, prev, f, patterns)
	return 0
}

func writeAnalyseText(stdout *os.File, prev *preview, f *optFlags, patterns []string) {
	fmt.Fprintf(stdout, "alloy %s  fingerprint %s\n", toolVersion, prev.Fingerprint)
	fmt.Fprintf(stdout, "go %s  %s/%s  patterns %s\n", prev.Build.GoVersion, prev.Build.GOOS, prev.Build.GOARCH, strings.Join(patterns, " "))
	fmt.Fprintf(stdout, "engine    plan (existing plan engine; no legacy engine, no new eligibility rules)\n")
	fmt.Fprintf(stdout, "strategies %s\n", strings.Join(f.strategies(), ", "))
	if sw := prev.slotSwitch(); sw != nil {
		fmt.Fprintf(stdout, "slots     %s\n", sw)
	}
	if a := f.assumptions(); len(a) > 0 {
		fmt.Fprintf(stdout, "assumptions accepted this run: %s (every site relying on one is marked conditional)\n", strings.Join(a, ", "))
	}
	sum := prev.summary()
	fmt.Fprintf(stdout, "\nsummary   %d proposed, %d declined, %d conditional on a trusted assumption, %d file(s) changed\n",
		sum.Proposed, sum.Declined, sum.Conditional, sum.Files)
	for _, s := range prev.Sites {
		state := "declined"
		note := s.Reason
		if s.Proposed {
			state = "proposed"
			note = "rewritten by the plan-engine reuse transform (see diff below)"
			if s.ClearElided {
				note += "; zeroing elided (fully overwritten by the next copy)"
			}
			if s.Region != "" {
				note += "; backed by region slab " + s.Region
			}
		}
		kind := s.Kind
		if kind == "" {
			kind = "byte-buffer"
		}
		fmt.Fprintf(stdout, "\nsite      %s\n", s.SiteID)
		fmt.Fprintf(stdout, "position  %s in %s (%s, %s)\n", s.Position, s.Function, s.Var, kind)
		if s.PlanID != "" && s.PlanID != s.SiteID {
			fmt.Fprintf(stdout, "plan      %s\n", s.PlanID)
		}
		fmt.Fprintf(stdout, "decision  %s: %s\n", state, note)
		if s.Assumption != "" || s.Conditional {
			fmt.Fprintf(stdout, "assumption %s (trusted, not proved)%s\n", s.Assumption, conditionalMark(s.Conditional))
		}
		if len(s.RetainedFields) > 0 {
			fmt.Fprintf(stdout, "retained  fields kept across reuse: %s\n", strings.Join(s.RetainedFields, ", "))
		}
		if s.AnalyserDecision != "" {
			fmt.Fprintf(stdout, "analyser  %s %s\n", s.AnalyserDecision, strings.Join(s.AnalyserReasons, ", "))
		}
	}
	if len(prev.Files) > 0 {
		fmt.Fprintln(stdout, "\nproposed source changes:")
		writeDiffs(stdout, prev)
	} else {
		fmt.Fprintln(stdout, "\nproposed source changes: none (0 eligible sites; stock Go retained)")
	}
	fmt.Fprintln(stdout, "\nanalyse/diff never edit the working tree. Run `alloy build -optimise` or `alloy test -optimise` to apply via a temporary -overlay.")
}

func conditionalMark(conditional bool) string {
	if conditional {
		return " [conditional]"
	}
	return ""
}

func writeDiffText(stdout *os.File, prev *preview, patterns []string) {
	fmt.Fprintf(stdout, "alloy %s  fingerprint %s  patterns %s\n", toolVersion, prev.Fingerprint, strings.Join(patterns, " "))
	sum := prev.summary()
	if len(prev.Files) == 0 {
		fmt.Fprintf(stdout, "no proposed changes (%d proposed, %d declined site(s); stock Go retained)\n", sum.Proposed, sum.Declined)
		return
	}
	writeDiffs(stdout, prev)
}

func writeDiffs(stdout *os.File, prev *preview) {
	for _, fl := range prev.Files {
		fmt.Fprint(stdout, fl.Diff)
	}
}

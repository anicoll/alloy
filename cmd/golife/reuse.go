package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reuse"
)

// reuseSite is a transformation site plus the analyser's own verdict, kept
// separate: the transformer proves its own conditions, and the analyser's
// classification shows how much of the opportunity the analyser itself sees.
type reuseSite struct {
	reuse.Site
	AnalyserDecision string   `json:"analyser_decision,omitempty"`
	AnalyserReasons  []string `json:"analyser_reasons,omitempty"`
}

type reuseOutput struct {
	Transformed int         `json:"transformed"`
	Rejected    int         `json:"rejected"`
	Sites       []reuseSite `json:"sites"`
	Overlay     string      `json:"overlay,omitempty"`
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
	res, err := reuse.Transform(prog.Packages, reuse.Options{MaxRetain: *maxRetain, TrustIOContract: *trustIO})
	if err != nil {
		fmt.Fprintf(stderr, "golife reuse: %v\n", err)
		return 1
	}

	// The analyser's verdict per allocation site, for comparison.
	verdict := map[string]lifetime.SiteReport{}
	for _, s := range lifetime.Analyse(prog, toolVersion).Sites {
		verdict[s.Position] = s
	}
	rep := reuseOutput{}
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
	fmt.Fprintf(stdout, "golife reuse: %d transformed, %d rejected (stock garbage collector retained; no memory is freed)\n", rep.Transformed, rep.Rejected)
	for _, s := range rep.Sites {
		state := "REJECTED   "
		note := s.Reason
		if s.Transformed {
			state = "TRANSFORMED"
			note = "buffer reused across iterations"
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
	return 0
}

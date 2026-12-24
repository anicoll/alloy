package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/reusecheck"
)

type reuseCheckReport struct {
	Tool          string         `json:"tool"`
	Command       string         `json:"command"`
	SchemaVersion int            `json:"schema_version"`
	Version       string         `json:"version"`
	Fingerprint   string         `json:"build_fingerprint"`
	Build         load.BuildInfo `json:"build"`
	*reusecheck.Report
}

// runReuseCheck exits with 0 without a definite finding, 1 with one, and 2 if
// the check could not run.
func runReuseCheck(ctx context.Context, args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("reuse-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "text or json")
	tags := fs.String("tags", "", "build tags")
	dir := fs.String("dir", "", "directory of the module")
	possible := fs.Bool("possible", false, "show possible findings too; most of them are false")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "alloy reuse-check: -format must be text or json, got %q\n", *format)
		return 2
	}
	// Nothing is written before the end, so there is nothing to clean up.
	defer context.AfterFunc(ctx, func() { os.Exit(130) })()
	opts := load.Options{Dir: *dir, Patterns: fs.Args(), Dependencies: true}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "alloy reuse-check: %v\n", err)
		return 2
	}
	rep := reuseCheckReport{"alloy", "reuse-check", 1, toolVersion, prog.Fingerprint, prog.Build, reusecheck.Check(prog)}
	if !*possible {
		rep.Findings = slices.DeleteFunc(rep.Findings, func(f reusecheck.Finding) bool { return f.Confidence == reusecheck.Possible })
	}
	root := prog.ModuleRoot()
	if *format == "json" {
		err = publish.JSON(stdout, rep, root)
	} else {
		_, err = fmt.Fprint(stdout, publish.Relative(reuseCheckText(rep.Report), root))
	}
	if err != nil {
		fmt.Fprintf(stderr, "alloy reuse-check: %v\n", err)
		return 2
	}
	if rep.Result == reusecheck.ResultFindings {
		return 1
	}
	return 0
}

func reuseCheckText(rep *reusecheck.Report) string {
	var w strings.Builder
	definite := 0
	for _, f := range rep.Findings {
		if f.Confidence == reusecheck.Definite {
			definite++
		}
	}
	fmt.Fprintf(&w, "%s: %d definite, %d possible, %d calls not followed\n", rep.Result, definite, rep.Possible, len(rep.Gaps))
	if rep.Possible > len(rep.Findings)-definite {
		fmt.Fprintf(&w, "the possible findings are hidden, because most of them are false; -possible shows them\n")
	}
	fmt.Fprintf(&w, "checked %d functions with %d pool Gets, %d pool Puts and %d buffer resets\n", rep.Functions, rep.Gets, rep.Puts, rep.Resets)
	for _, f := range rep.Findings {
		fmt.Fprintf(&w, "\n%s: %s (%s) in %s\n  %s\n", f.Position, f.Code, f.Confidence, f.Function, f.Message)
		for i, s := range f.Path {
			fmt.Fprintf(&w, "  %d. %s  %s\n", i+1, s.What, s.Position)
		}
		fmt.Fprintf(&w, "  fix: %s\n", f.Fix)
	}
	if len(rep.Gaps) > 0 {
		fmt.Fprintf(&w, "\nnot followed: these calls got pooled memory, and nothing is known about what they keep\n")
		for _, g := range rep.Gaps {
			fmt.Fprintf(&w, "  %s: %s\n", g.Position, g.Callee)
		}
	}
	if len(rep.Unfollowed) > 0 {
		fmt.Fprintf(&w, "\nnot checked: these functions are too large or could not be read\n")
		for _, fn := range rep.Unfollowed {
			fmt.Fprintf(&w, "  %s\n", fn)
		}
	}
	return w.String()
}

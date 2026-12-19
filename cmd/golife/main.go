// Command golife is a standalone analyser for inferred lifetimes in Go.
//
// Usage:
//
//	golife analyse [-format=json|text] [-tags=a,b] [-dir=d] [patterns...]
//	golife version
//
// In analysis mode every unresolved site stays with stock Go: golife
// only reports evidence, it never transforms the analysed program.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

const toolVersion = "0.1.0-dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr *os.File) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: golife <analyse|version> [options] [patterns...]")
		return 2
	}
	switch args[0] {
	case "version", "-version", "--version":
		fmt.Fprintf(stdout, "golife %s\n", toolVersion)
		return 0
	case "analyse":
		return runAnalyse(args[1:], stdout, stderr)
	case "help", "-help", "--help":
		fmt.Fprintln(stdout, "usage: golife <analyse|version> [options] [patterns...]")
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
	opts := load.Options{Patterns: patterns, Dir: *dir}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife analyse: %v\n", err)
		return 1
	}
	rep := lifetime.Analyse(prog, toolVersion)
	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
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
		fmt.Fprintf(stdout, "properties  lifetime_safety=%s ownership_closure=%s bounded_retention=%s reclamation_progress=%s\n",
			s.Properties.LifetimeSafety, s.Properties.OwnershipClosure, s.Properties.BoundedRetention, s.Properties.ReclamationProgress)
		if s.ProcessLifetimeRoot {
			fmt.Fprintf(stdout, "retention process-lifetime root: %s\n", s.RetentionRoot)
		} else if s.RetentionRoot != "" {
			fmt.Fprintf(stdout, "retention root: %s\n", s.RetentionRoot)
		}
		if len(s.Path) > 0 {
			fmt.Fprintf(stdout, "path      %s\n", lifetime.RenderPath(s.Path))
		}
		if s.Decision == lifetime.DecisionCandidate && s.Release != nil {
			fmt.Fprintf(stdout, "decision  candidate, unique transfer\n")
			fmt.Fprintf(stdout, "release   after %s (%s) in %s", s.Release.After, s.Release.Kind, s.Release.Function)
			if s.Release.Position != "" {
				fmt.Fprintf(stdout, " @%s", s.Release.Position)
			}
			fmt.Fprintln(stdout)
			for _, extra := range releasesTail(s) {
				fmt.Fprintf(stdout, "release   after %s (%s) in %s", extra.After, extra.Kind, extra.Function)
				if extra.Position != "" {
					fmt.Fprintf(stdout, " @%s", extra.Position)
				}
				fmt.Fprintln(stdout)
			}
			if len(s.PendingChecks) > 0 {
				fmt.Fprintf(stdout, "pending   %s\n", strings.Join(s.PendingChecks, ", "))
			}
		} else if s.Decision == lifetime.DecisionRegionCandidate {
			fmt.Fprintf(stdout, "decision  region_candidate (bounded loop cohort; no release point yet)\n")
			for _, r := range s.Reasons {
				fmt.Fprintf(stdout, "reason    %s: %s\n", r.Code, r.Detail)
			}
			if len(s.PendingChecks) > 0 {
				fmt.Fprintf(stdout, "pending   %s\n", strings.Join(s.PendingChecks, ", "))
			}
		} else {
			fmt.Fprintf(stdout, "decision  unknown\n")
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
	return 0
}

func releasesTail(s lifetime.SiteReport) []lifetime.ReleaseReport {
	if len(s.Releases) <= 1 {
		return nil
	}
	return s.Releases[1:]
}

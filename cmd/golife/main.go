// Command golife is a standalone analyser for inferred lifetimes in Go.
//
// Usage:
//
//	golife analyse [-format=json|text] [-tags=a,b] [patterns...]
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

	"github.com/anicoll/alloy/internal/flow"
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

type siteJSON struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Object   string `json:"object"`
	Function string `json:"function"`
	Position string `json:"position"`
	InLoop   bool   `json:"in_loop"`
}

type inventoryReport struct {
	Tool          string         `json:"tool"`
	SchemaVersion int            `json:"schema_version"`
	Version       string         `json:"version"`
	Fingerprint   string         `json:"fingerprint"`
	Build         load.BuildInfo `json:"build"`
	Sites         []siteJSON     `json:"sites"`
}

func runAnalyse(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("analyse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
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
	opts := load.Options{Patterns: patterns}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife analyse: %v\n", err)
		return 1
	}
	g := flow.Build(prog)
	rep := inventoryReport{
		Tool:          "golife",
		SchemaVersion: 1,
		Version:       toolVersion,
		Fingerprint:   prog.Fingerprint,
		Build:         prog.Build,
	}
	for _, s := range g.AllocSites() {
		rep.Sites = append(rep.Sites, siteJSON{
			ID:       s.ID,
			Kind:     s.Kind,
			Object:   s.Object,
			Function: s.Function.String(),
			Position: s.Position,
			InLoop:   s.InLoop,
		})
	}
	if rep.Sites == nil {
		rep.Sites = []siteJSON{}
	}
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
		loop := ""
		if s.InLoop {
			loop = "  [in loop]"
		}
		fmt.Fprintf(stdout, "site      %s\n", s.ID)
		fmt.Fprintf(stdout, "  object  %s (%s)\n", s.Object, s.Kind)
		fmt.Fprintf(stdout, "  func    %s\n%s", s.Function, loopSuffix(loop))
	}
	return 0
}

func loopSuffix(loop string) string {
	if loop == "" {
		return ""
	}
	return "  loop    allocation site is inside a loop\n"
}

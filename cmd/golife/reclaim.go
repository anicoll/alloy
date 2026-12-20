package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

// runReclaim implements `golife reclaim`: it prints the reclamation plan
// for every allocation, the shared representation consumed by verification
// and transformation (issue #44 §1).
func runReclaim(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("reclaim", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	all := fs.Bool("all", false, "include plans that decline transformation and keep ordinary allocation")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife reclaim: -format must be text or json, got %q\n", *format)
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
		fmt.Fprintf(stderr, "golife reclaim: %v\n", err)
		return 1
	}
	set := reclaim.Build(prog, toolVersion)
	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(set); err != nil {
			fmt.Fprintf(stderr, "golife reclaim: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "golife reclaim: %d allocations, %d buffer-reuse plans (%d conditional), %d typed-reuse plans, %d declined\n",
		set.Summary.Plans, set.Summary.BufferReuse, set.Summary.Conditional, set.Summary.TypedReuse, set.Summary.Declined)
	for _, p := range set.Plans {
		if p.Strategy != reclaim.BufferReuse && p.Strategy != reclaim.TypedReuse && !*all {
			continue
		}
		fmt.Fprintf(stdout, "%-14s %s in %s [%s, %s lifetime, static %s]\n", p.Strategy, p.Allocation.Position, p.Allocation.Function, p.Ownership, p.Lifetime.Scope, p.Verification.Static)
		for _, a := range p.Assumptions {
			fmt.Fprintf(stdout, "    assumes %s: %s (%s)\n", a.Code, a.Detail, a.Evidence)
		}
		for _, d := range p.Declines {
			fmt.Fprintf(stdout, "    declined %s/%s: %s\n", d.Category, d.Code, d.Detail)
		}
		if p.Strategy == reclaim.BufferReuse {
			fmt.Fprintf(stdout, "    backend must enforce: %s\n", strings.Join(p.Requirements, ", "))
		}
		if p.Typed != nil {
			fmt.Fprintf(stdout, "    typed %s %s (pointer-containing: %v)\n", p.Typed.Shape, p.Typed.Type, p.Typed.Reset.PointerContaining)
			if p.Strategy == reclaim.TypedReuse {
				fmt.Fprintf(stdout, "    backend must enforce: %s\n", strings.Join(p.Requirements, ", "))
			}
		}
	}
	return 0
}

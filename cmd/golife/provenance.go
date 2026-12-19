package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/provenance"
)

// runProvenance implements `golife provenance`: decode and reflection
// creation sites with their destination field trees (issue #77). It
// reports; it never rewrites code.
func runProvenance(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("provenance", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "golife provenance: -format must be text or json, got %q\n", *format)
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
		fmt.Fprintf(stderr, "golife provenance: %v\n", err)
		return 1
	}
	rep := provenance.Static(prog, toolVersion, nil)
	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "golife provenance: %v\n", err)
			return 1
		}
		return 0
	}
	s := rep.Summary
	fmt.Fprintf(stdout, "golife provenance: %d site(s): %d with a known destination, %d unresolved, %d dynamic field(s)\n", s.Sites, s.Resolved, s.Unresolved, s.Dynamic)
	for _, st := range rep.Sites {
		if !st.Resolved {
			fmt.Fprintf(stdout, "UNRESOLVED %s %s %s: %s\n", st.Position, st.Function, st.Entry, st.Why)
			continue
		}
		fmt.Fprintf(stdout, "%s %s %s %s -> %s\n", st.Kind, st.Position, st.Function, st.Entry, st.Dest)
		for _, f := range st.Fields {
			if f.Sink == provenance.SinkNone && !f.Omitted {
				continue
			}
			note := f.Sink
			if f.Omitted {
				note = "omitted"
			}
			if f.Why != "" {
				note += ": " + f.Why
			}
			fmt.Fprintf(stdout, "    %-40s %s\n", f.Path, note)
		}
	}
	return 0
}

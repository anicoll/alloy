package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/provenance"
	"github.com/anicoll/alloy/pkg/ownership"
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
	prof := fs.String("profile", "", "join this exact allocation profile (pprof) to the sites instead of reporting only the static trees")
	retained := fs.String("retained", "", "ownership walk JSON (bench/provdecode -ownership-out) giving the retained storage per field")
	goVersion := fs.String("go-version", "", "toolchain that produced the profile (default: this tool's runtime version)")
	appPkgs := fs.String("app-packages", "main", "comma-separated package names of application code")
	ops := fs.Int("ops", 0, "operations the profile covers (default: from -retained)")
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
	if *prof != "" {
		return provenanceProfile(rep, *prof, *retained, *goVersion, *appPkgs, *ops, *format, stdout, stderr)
	}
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

type retainedFile struct {
	Ops       int             `json:"ops"`
	GoVersion string          `json:"go_version"`
	Tree      *ownership.Tree `json:"tree"`
}

func provenanceProfile(static *provenance.Report, profPath, retainedPath, goVersion, appPkgs string, ops int, format string, stdout, stderr *os.File) int {
	p, err := provenance.LoadProfile(profPath)
	if err != nil {
		fmt.Fprintf(stderr, "golife provenance: %v\n", err)
		return 1
	}
	opts := provenance.ProfileOptions{GoVersion: goVersion, Sites: static.Sites, Ops: ops, AppPackages: strings.Split(appPkgs, ",")}
	if retainedPath != "" {
		b, err := os.ReadFile(retainedPath)
		if err != nil {
			fmt.Fprintf(stderr, "golife provenance: %v\n", err)
			return 1
		}
		var rf retainedFile
		if err := json.Unmarshal(b, &rf); err != nil || rf.Tree == nil || rf.Tree.Root == nil {
			fmt.Fprintf(stderr, "golife provenance: %s is not an ownership walk\n", retainedPath)
			return 1
		}
		opts.Tree = rf.Tree
		if opts.Ops == 0 {
			opts.Ops = rf.Ops
		}
		if opts.GoVersion == "" {
			opts.GoVersion = rf.GoVersion
		}
	}
	if opts.GoVersion == "" {
		opts.GoVersion = runtime.Version()
	}
	rep, err := provenance.Join(p, opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife provenance: %v\n", err)
		return 1
	}
	if format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "golife provenance: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "golife provenance: %d byte(s) allocated, %d attributed to a version-allowlisted helper (%.1f%%), %d unknown; toolchain %s supported=%v\n",
		rep.TotalBytes, rep.AttributedBytes, pct(rep.AttributedBytes, rep.TotalBytes), rep.UnknownBytes, rep.GoVersion, rep.Supported)
	for _, r := range rep.Rows {
		site := r.Site
		if site == "" {
			site = "(no decode site)"
		}
		fmt.Fprintf(stdout, "%6.2f%% %10d B  %-40s %-18s %-22s %s\n", r.Share*100, r.Bytes, r.Helper, r.Mechanism, r.Ownership, site)
		if r.Why != "" {
			fmt.Fprintf(stdout, "        why unknown: %s\n", r.Why)
		}
	}
	for _, s := range rep.Sinks {
		fmt.Fprintf(stdout, "sink %-14s %6.1f alloc/op  allocated %9.0f B/op  retained %9.0f B/op  superseded %9.0f B/op  x%.2f\n", s.Sink, s.ObjectsPerOp, s.AllocatedPerOp, s.RetainedPerOp, s.SupersededPerOp, s.GrowthFactor)
	}
	for i, f := range rep.Fields {
		if i == 12 {
			break
		}
		fmt.Fprintf(stdout, "field %-34s %-6s %9.0f B/op (heap walk)\n", f.Path, f.Kind, f.BytesPerOp)
	}
	return 0
}

func pct(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

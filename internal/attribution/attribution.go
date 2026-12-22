// Package attribution groups a Go allocation (pprof) profile by the code
// that performed the allocation: module, module version, package,
// function and source location, with inlining and calling context. It
// answers "where does the allocation cost live" across the whole
// dependency graph, not only in application packages.
//
// Every allocated byte is placed in exactly one class (application,
// standard library, third party, runtime, compiler generated, or
// unresolved), so the class totals always sum to the profile total.
// Runtime and compiler-generated allocation are kept apart from
// ordinary source-level allocation opportunities.
package attribution

import (
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/google/pprof/profile"
)

// Classes partition the profile; every sample lands in exactly one.
const (
	ClassApplication       = "application"
	ClassStdlib            = "stdlib"
	ClassThirdParty        = "third_party"
	ClassRuntime           = "runtime"
	ClassCompilerGenerated = "compiler_generated"
	// ClassUnresolved: the sample has no usable frame, or its package is
	// not known to the module resolver and cannot be placed safely.
	ClassUnresolved = "unresolved"
)

// Classes lists the classes in report order.
var Classes = []string{ClassApplication, ClassStdlib, ClassThirdParty, ClassRuntime, ClassCompilerGenerated, ClassUnresolved}

// Group-by dimensions.
const (
	ByClass    = "class"
	ByModule   = "module"
	ByPackage  = "package"
	ByFunction = "function"
	ByLocation = "location"
)

// GroupDimensions lists every supported dimension.
var GroupDimensions = []string{ByClass, ByModule, ByPackage, ByFunction, ByLocation}

// Module identifies the module that provides a package.
type Module struct {
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
}

// Resolver maps package import paths to their module and says which
// packages belong to the application. A nil *Resolver is valid: it falls
// back to path heuristics and reports such samples as unresolved when the
// heuristic is not safe.
type Resolver struct {
	// Packages maps import path -> providing module. Standard library
	// packages are not listed (they have no module).
	Packages map[string]Module
	// Std is the set of standard library import paths, when known.
	Std map[string]bool
	// MainModules are the module paths whose packages are application code.
	MainModules map[string]bool
}

// Cost is an object/byte pair.
type Cost struct {
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

func (c *Cost) add(objects, bytes int64) { c.Objects += objects; c.Bytes += bytes }

// Group is one row of a grouped report.
type Group struct {
	Key     string  `json:"key"`
	Class   string  `json:"class,omitempty"`
	Module  string  `json:"module,omitempty"`
	Version string  `json:"module_version,omitempty"`
	Objects int64   `json:"objects"`
	Bytes   int64   `json:"bytes"`
	Share   float64 `json:"share"`
	// InlinedBytes is the part of Bytes whose frame was inlined into a
	// caller, and InlinedInto the functions it was inlined into.
	InlinedBytes int64    `json:"inlined_bytes,omitempty"`
	InlinedInto  []string `json:"inlined_into,omitempty"`
	// Callers are the physical calling functions, heaviest first (function
	// and location rows only).
	Callers []CallerCost `json:"callers,omitempty"`
	// InScope says whether the package is inside the analysis scope
	// (package rows, when Options.InScope is set).
	InScope *bool `json:"in_scope,omitempty"`
}

// ScopeSummary splits source-level allocation by analysis scope. Runtime,
// compiler-generated and unresolved allocation has no source-level
// opportunity and is kept apart as NotSource.
type ScopeSummary struct {
	Analysed   Cost `json:"analysed"`
	Unanalysed Cost `json:"unanalysed"`
	NotSource  Cost `json:"not_source"`
}

// CallerCost is the cost reached through one calling function.
type CallerCost struct {
	Function string `json:"function"`
	Bytes    int64  `json:"bytes"`
}

// Report is the machine-readable attribution report.
type Report struct {
	Tool          string `json:"tool"`
	SchemaVersion int    `json:"schema_version"`
	Profile       string `json:"profile"`
	Samples       int    `json:"samples"`
	// SamplingWarning is set unless the profile is exact (period 1).
	SamplingWarning string `json:"sampling_warning,omitempty"`
	Total           Cost   `json:"total"`
	// ByClass always lists every class so a missing class is visible.
	ByClass []Group `json:"by_class"`
	// Groups holds the requested dimensions, each sorted by bytes.
	Groups map[string][]Group `json:"groups"`
	// Omitted counts rows dropped by Options.Top per dimension, so the
	// remainder is never silently lost: the "other" row carries its cost.
	Omitted map[string]int `json:"omitted,omitempty"`
	// Scope is set when Options.InScope is given: how much source-level
	// allocation lies inside and outside the analysed packages.
	Scope *ScopeSummary `json:"scope,omitempty"`
}

// Options controls Build.
type Options struct {
	// GroupBy lists the dimensions to report; empty means all.
	GroupBy []string
	// Top keeps the heaviest N rows per dimension and folds the rest into
	// an "other" row. Zero keeps every row.
	Top int
	// Resolver places packages in modules; may be nil.
	Resolver *Resolver
	// InScope, when set, reports which packages the analysis covers.
	InScope func(pkg string) bool
}

type acc struct {
	Group
	callers map[string]int64
	inlined map[string]bool
}

// Build reads a pprof allocation profile and attributes every sample.
func Build(profilePath string, opts Options) (*Report, error) {
	f, err := os.Open(profilePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	prof, err := profile.Parse(f)
	if err != nil {
		return nil, fmt.Errorf("parse allocation profile: %w", err)
	}
	return FromProfile(prof, profilePath, opts)
}

// FromProfile attributes an already-parsed profile.
func FromProfile(prof *profile.Profile, name string, opts Options) (*Report, error) {
	objIdx, bytesIdx := -1, -1
	for i, st := range prof.SampleType {
		switch st.Type {
		case "alloc_objects":
			objIdx = i
		case "alloc_space":
			bytesIdx = i
		}
	}
	if objIdx < 0 || bytesIdx < 0 {
		return nil, fmt.Errorf("allocation profile needs alloc_objects and alloc_space sample types")
	}
	dims := opts.GroupBy
	if len(dims) == 0 {
		dims = GroupDimensions
	}
	for _, d := range dims {
		if !contains(GroupDimensions, d) {
			return nil, fmt.Errorf("unknown group dimension %q (want one of %s)", d, strings.Join(GroupDimensions, ", "))
		}
	}

	rep := &Report{Tool: "golife attribute", SchemaVersion: 1, Profile: name, Samples: len(prof.Sample), SamplingWarning: SamplingWarning(prof), Groups: map[string][]Group{}}
	tables := map[string]map[string]*acc{}
	for _, d := range dims {
		tables[d] = map[string]*acc{}
	}
	classTable := map[string]*acc{}

	for _, s := range prof.Sample {
		if objIdx >= len(s.Value) || bytesIdx >= len(s.Value) {
			continue
		}
		objects, bytes := s.Value[objIdx], s.Value[bytesIdx]
		rep.Total.add(objects, bytes)
		fr := leaf(s)
		pl := place(fr, opts.Resolver)

		if opts.InScope != nil {
			if rep.Scope == nil {
				rep.Scope = &ScopeSummary{}
			}
			switch {
			case pl.class == ClassRuntime || pl.class == ClassCompilerGenerated || pl.class == ClassUnresolved:
				rep.Scope.NotSource.add(objects, bytes)
			case opts.InScope(pl.pkg):
				rep.Scope.Analysed.add(objects, bytes)
			default:
				rep.Scope.Unanalysed.add(objects, bytes)
			}
		}
		touch(classTable, pl.class, pl, fr, objects, bytes, false)
		for _, d := range dims {
			key := ""
			switch d {
			case ByClass:
				key = pl.class
			case ByModule:
				key = pl.module
				if key == "" {
					key = "(" + pl.class + ")"
				}
			case ByPackage:
				key = pl.pkg
				if key == "" {
					key = "(" + pl.class + ")"
				}
			case ByFunction:
				key = fr.function
				if key == "" {
					key = "(" + pl.class + ")"
				}
			case ByLocation:
				key = fr.location()
				if key == "" {
					key = "(" + pl.class + ")"
				}
			}
			touch(tables[d], key, pl, fr, objects, bytes, d == ByFunction || d == ByLocation)
		}
	}

	for _, c := range Classes {
		a := classTable[c]
		g := Group{Key: c, Class: c}
		if a != nil {
			g = a.finish()
		}
		g.Share = share(g.Bytes, rep.Total.Bytes)
		rep.ByClass = append(rep.ByClass, g)
	}
	for _, d := range dims {
		var rows []Group
		for _, a := range tables[d] {
			g := a.finish()
			g.Share = share(g.Bytes, rep.Total.Bytes)
			if d == ByPackage && opts.InScope != nil && g.Class != ClassRuntime && g.Class != ClassCompilerGenerated && g.Class != ClassUnresolved {
				in := opts.InScope(g.Key)
				g.InScope = &in
			}
			rows = append(rows, g)
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Bytes != rows[j].Bytes {
				return rows[i].Bytes > rows[j].Bytes
			}
			return rows[i].Key < rows[j].Key
		})
		if opts.Top > 0 && len(rows) > opts.Top {
			rest := Group{Key: "other"}
			for _, g := range rows[opts.Top:] {
				rest.Objects += g.Objects
				rest.Bytes += g.Bytes
			}
			rest.Share = share(rest.Bytes, rep.Total.Bytes)
			if rep.Omitted == nil {
				rep.Omitted = map[string]int{}
			}
			rep.Omitted[d] = len(rows) - opts.Top
			rows = append(rows[:opts.Top:opts.Top], rest)
		}
		rep.Groups[d] = rows
	}
	return rep, nil
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func share(part, total int64) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) / float64(total)
}

func touch(table map[string]*acc, key string, pl placement, fr frame, objects, bytes int64, detail bool) {
	a := table[key]
	if a == nil {
		a = &acc{Group: Group{Key: key, Class: pl.class, Module: pl.module, Version: pl.version}, callers: map[string]int64{}, inlined: map[string]bool{}}
		table[key] = a
	}
	if a.Class != pl.class {
		a.Class = "" // a row spanning classes (e.g. a module row never does, a location row could not)
	}
	a.Objects += objects
	a.Bytes += bytes
	if detail && len(fr.inlinedInto) > 0 {
		a.InlinedBytes += bytes
		for _, fn := range fr.inlinedInto {
			a.inlined[fn] = true
		}
	}
	if detail && fr.caller != "" {
		a.callers[fr.caller] += bytes
	}
}

func (a *acc) finish() Group {
	g := a.Group
	for fn := range a.inlined {
		g.InlinedInto = append(g.InlinedInto, fn)
	}
	sort.Strings(g.InlinedInto)
	for fn, b := range a.callers {
		g.Callers = append(g.Callers, CallerCost{Function: fn, Bytes: b})
	}
	sort.Slice(g.Callers, func(i, j int) bool {
		if g.Callers[i].Bytes != g.Callers[j].Bytes {
			return g.Callers[i].Bytes > g.Callers[j].Bytes
		}
		return g.Callers[i].Function < g.Callers[j].Function
	})
	if len(g.Callers) > 5 {
		g.Callers = g.Callers[:5]
	}
	return g
}

// frame is the allocating frame of a sample plus its context.
type frame struct {
	function    string
	file        string
	line        int64
	inlinedInto []string // functions the frame was inlined into, innermost first
	caller      string   // physical calling function
	valid       bool
}

func (f frame) location() string {
	if !f.valid || f.file == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", f.file, f.line)
}

// leaf returns the allocating frame: the innermost inline frame of the
// leaf location, with the rest of that location's inline chain as the
// inlining context and the next location's function as the caller.
func leaf(s *profile.Sample) frame {
	for i, loc := range s.Location {
		if len(loc.Line) == 0 || loc.Line[0].Function == nil {
			continue
		}
		fr := frame{valid: true, function: loc.Line[0].Function.Name, file: loc.Line[0].Function.Filename, line: loc.Line[0].Line}
		for _, l := range loc.Line[1:] {
			if l.Function != nil {
				fr.inlinedInto = append(fr.inlinedInto, l.Function.Name)
			}
		}
		// The physical caller is the outermost frame of this location when
		// inlined, otherwise the next location's innermost function.
		switch {
		case len(fr.inlinedInto) > 0:
			fr.caller = fr.inlinedInto[len(fr.inlinedInto)-1]
		default:
			for _, next := range s.Location[i+1:] {
				if len(next.Line) > 0 && next.Line[0].Function != nil {
					fr.caller = next.Line[0].Function.Name
					break
				}
			}
		}
		return fr
	}
	return frame{}
}

type placement struct {
	class   string
	module  string
	version string
	pkg     string
}

// place classifies the allocating frame.
func place(fr frame, r *Resolver) placement {
	if !fr.valid || fr.function == "" {
		return placement{class: ClassUnresolved}
	}
	name := fr.function
	switch {
	case fr.file == "<autogenerated>", strings.HasSuffix(name, "-fm"),
		strings.Contains(name, ".gowrap"), strings.Contains(name, ".deferwrap"):
		return placement{class: ClassCompilerGenerated, pkg: PackageOf(name)}
	}
	pkg := PackageOf(name)
	if pkg == "runtime" || strings.HasPrefix(pkg, "runtime/") || strings.HasPrefix(pkg, "internal/runtime/") {
		return placement{class: ClassRuntime, pkg: pkg}
	}
	if pkg == "" {
		return placement{class: ClassUnresolved}
	}
	// Profiles name a main package "main" whatever its import path.
	if pkg == "main" {
		pl := placement{class: ClassApplication, pkg: "main"}
		if r != nil {
			for m := range r.MainModules {
				pl.module = m
				break
			}
		}
		return pl
	}
	if r != nil {
		if r.Std[pkg] || strings.HasPrefix(pkg, "vendor/") {
			return placement{class: ClassStdlib, pkg: pkg, module: "std"}
		}
		if m, ok := r.Packages[pkg]; ok {
			cls := ClassThirdParty
			if r.MainModules[m.Path] {
				cls = ClassApplication
			}
			return placement{class: cls, pkg: pkg, module: m.Path, version: m.Version}
		}
		// Known resolver but unknown package: only the no-dot standard
		// library shape is safe to assume.
		if looksStd(pkg) {
			return placement{class: ClassStdlib, pkg: pkg, module: "std"}
		}
		return placement{class: ClassUnresolved, pkg: pkg}
	}
	if looksStd(pkg) {
		return placement{class: ClassStdlib, pkg: pkg, module: "std"}
	}
	return placement{class: ClassUnresolved, pkg: pkg}
}

// looksStd reports the standard library import-path shape: the first path
// element has no dot (golang.org/x/... and github.com/... do).
func looksStd(pkg string) bool {
	if strings.HasPrefix(pkg, "vendor/") {
		return true
	}
	first, _, _ := strings.Cut(pkg, "/")
	return !strings.Contains(first, ".")
}

// PackageOf extracts the import path from a pprof function name such as
// "net/http.(*Transport).roundTrip", "encoding/json.Marshal" or
// "example.com/x.v2/pkg.F[...]". The package path ends at the first dot
// after the last slash that precedes the symbol.
func PackageOf(function string) string {
	// Strip generic instantiation brackets so slashes inside type
	// arguments do not confuse the last-slash search.
	if i := strings.Index(function, "["); i >= 0 {
		function = function[:i]
	}
	slash := strings.LastIndex(function, "/")
	dot := strings.Index(function[slash+1:], ".")
	if dot < 0 {
		return ""
	}
	// The runtime escapes dots in the last path element as %2e.
	return strings.ReplaceAll(function[:slash+1+dot], "%2e", ".")
}

// StripTypeArgs removes generic instantiation brackets, so that pprof's
// "pkg.F[...]" and SSA's "pkg.F[int]" name the same source function. Several
// instantiations of one function then share a name.
func StripTypeArgs(function string) string {
	if !strings.Contains(function, "[") {
		return function
	}
	var sb strings.Builder
	depth := 0
	for _, r := range function {
		switch {
		case r == '[':
			depth++
		case r == ']' && depth > 0:
			depth--
		case depth == 0:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// SamplingWarning says why the byte and object figures of prof are estimates,
// or returns "" for an exact (MemProfileRate=1) profile.
func SamplingWarning(prof *profile.Profile) string {
	switch {
	case prof.Period == 1:
		return ""
	case prof.Period <= 0:
		return "the profile records no sampling period; shares and bounds may be estimates, with no interval"
	}
	return fmt.Sprintf("the profile samples one allocation per %d bytes (MemProfileRate != 1); counts, shares and bounds are estimates, with no interval. Profile with runtime.MemProfileRate = 1", prof.Period)
}

// ShortFunction trims the package path from a function name for display.
func ShortFunction(function string) string {
	pkg := PackageOf(function)
	if pkg == "" {
		return function
	}
	return path.Base(pkg) + strings.TrimPrefix(function, pkg)
}

package effects

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/summary"
)

// Result ownership classes.
const (
	OwnerValue   = "value"          // no pointers: nothing to own
	OwnerFresh   = "fresh"          // newly allocated in the callee; the caller owns it
	OwnerAlias   = "alias"          // aliases the argument(s) in AliasOf
	OwnerMixed   = "alias_or_fresh" // either, depending on the path
	OwnerUnknown = "unknown"        // origin not established (global, unmodelled call, ...)
)

// ResultReport describes one result of a function.
type ResultReport struct {
	Index     int    `json:"index"`
	Type      string `json:"type"`
	Ownership string `json:"ownership"`
	AliasOf   []int  `json:"alias_of,omitempty"`
}

// FuncReport is one function's reusable, package-qualified summary.
type FuncReport struct {
	Function string           `json:"function"`
	Package  string           `json:"package"`
	Module   string           `json:"module,omitempty"`
	Version  string           `json:"module_version,omitempty"`
	Class    string           `json:"class"`
	Evidence summary.Evidence `json:"evidence"`
	Known    bool             `json:"known"`
	Params   []ParamSummary   `json:"params,omitempty"`
	Results  []ResultReport   `json:"results,omitempty"`
	Unknown  []string         `json:"unknown,omitempty"`
	// RelyingOn lists the explicit contracts the summary is conditional on.
	RelyingOn []string `json:"relying_on,omitempty"`
}

// Describe renders the analysed functions' summaries with their package,
// module and evidence, ordered by package then function.
func Describe(g *flow.Graph, sums Summaries) []FuncReport {
	var out []FuncReport
	for _, fn := range g.Functions {
		s := sums[fn]
		if s == nil {
			continue
		}
		pkg := packageOf(fn)
		o := g.Prog.OriginOf(pkg)
		r := FuncReport{Function: fn.String(), Package: pkg, Module: o.Module, Version: o.Version, Class: o.Class,
			Evidence: s.Evidence, Known: s.Known, Params: s.Params, Unknown: s.UnknownReasons, RelyingOn: s.RelyingOn}
		res := fn.Signature.Results()
		for i := 0; i < res.Len(); i++ {
			rr := ResultReport{Index: i, Type: res.At(i).Type().String(), AliasOf: s.ReturnsFromParam[i]}
			fresh := false
			for _, x := range s.ReturnsFreshResults {
				fresh = fresh || x == i
			}
			switch alias := len(rr.AliasOf) > 0; {
			case !flow.TypeHasPointer(res.At(i).Type()):
				rr.Ownership = OwnerValue
			case alias && fresh:
				rr.Ownership = OwnerMixed
			case alias:
				rr.Ownership = OwnerAlias
			case fresh && s.Known:
				rr.Ownership = OwnerFresh
			default:
				rr.Ownership = OwnerUnknown
			}
			r.Results = append(r.Results, rr)
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Function < out[j].Function
	})
	return out
}

func packageOf(fn *ssa.Function) string {
	for f := fn; f != nil; f = f.Origin() {
		if f.Pkg != nil && f.Pkg.Pkg != nil {
			return f.Pkg.Pkg.Path()
		}
	}
	return ""
}

// WriteText renders function summaries as readable blocks.
func WriteText(w io.Writer, rs []FuncReport) {
	for _, r := range rs {
		fmt.Fprintf(w, "\nfunction  %s\n", r.Function)
		fmt.Fprintf(w, "origin    %s %s", r.Class, r.Package)
		if r.Module != "" {
			fmt.Fprintf(w, " (%s", r.Module)
			if r.Version != "" {
				fmt.Fprintf(w, "@%s", r.Version)
			}
			fmt.Fprint(w, ")")
		}
		fmt.Fprintf(w, "\nevidence  %s", r.Evidence)
		if !r.Known {
			fmt.Fprintf(w, " (incomplete: %s)", strings.Join(r.Unknown, ", "))
		}
		fmt.Fprintln(w)
		if len(r.RelyingOn) > 0 {
			fmt.Fprintf(w, "relying on %s\n", strings.Join(r.RelyingOn, "; "))
		}
		for _, p := range r.Params {
			if !p.IsPointer {
				continue
			}
			fmt.Fprintf(w, "param %d   %s %s:%s\n", p.Index, p.Name, p.Type, flags(p, r.Known))
		}
		for _, res := range r.Results {
			if res.Ownership == OwnerValue {
				continue
			}
			fmt.Fprintf(w, "result %d  %s", res.Index, res.Ownership)
			if len(res.AliasOf) > 0 {
				fmt.Fprintf(w, " of param %v", res.AliasOf)
			}
			fmt.Fprintln(w)
		}
	}
}

func flags(p ParamSummary, known bool) string {
	var f []string
	add := func(on bool, name string) {
		if on {
			f = append(f, name)
		}
	}
	add(p.Read, "read")
	add(p.Written, "mutate")
	add(p.Returned, "returned")
	add(p.Retained, "retain")
	add(p.GlobalPublished, "global-publish")
	add(p.StoredIntoParam, "stored-into-param")
	add(p.Boxed, "boxed")
	add(p.Captured, "closure-capture")
	add(p.Spawned, "goroutine")
	add(p.SentReference, "channel-send")
	add(p.PanicExit, "panic-exit")
	if len(f) == 0 {
		if !known {
			return " no effect observed (summary incomplete: not a borrow proof)"
		}
		return " none (borrowed, not retained)"
	}
	return " " + strings.Join(f, ", ")
}

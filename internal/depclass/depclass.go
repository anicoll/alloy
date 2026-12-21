// Package depclass says where a change would have to be made to reclaim an
// allocation that lives in imported code (issue #45 §7): by the caller, by
// the dependency itself, across a package boundary, only under an explicit
// external contract, or not at all. It classifies the structure of the
// traced lifetime; whether the analyser also proves the release safe is a
// separate field, so that better attribution is never read as better
// transformation eligibility.
package depclass

import (
	"fmt"
	"sort"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/check"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// Classes of an allocation site, by where a transformation would live.
const (
	// Application: the site is in application code; not a dependency
	// opportunity and reported only for completeness.
	Application = "application"
	// CallerTransformable: a dependency allocates and returns the value
	// and its use ends in the caller's packages, so the caller can reclaim it.
	CallerTransformable = "caller_transformable"
	// DependencyTransformable: the allocation is a temporary entirely
	// contained in the dependency's own code.
	DependencyTransformable = "dependency_transformable"
	// CrossBoundaryLifetime: created in one package and retained
	// (stored, boxed, captured, sent) where another package can see it.
	CrossBoundaryLifetime = "cross_boundary_lifetime"
	// ContractDependent: eligibility hinges on the effects of a callee
	// that has no analysed body, so an explicit external effect contract
	// is the only way to decide it.
	ContractDependent = "contract_dependent"
	// NonTransformable: no supported automatic reclamation strategy.
	NonTransformable = "non_transformable"
)

// Classes lists the classes in report order.
var Classes = []string{Application, CallerTransformable, DependencyTransformable, CrossBoundaryLifetime, ContractDependent, NonTransformable}

// retention blockers: the tracked value outlives the call that made it.
var retention = map[string]bool{
	"store_escape": true, "store_to_map": true, "interface_box": true, "panic_escape": true,
	"closure_capture_escape": true, "channel_reference_transfer": true, "returned_to_unknown_caller": true,
}

// contract blockers: the effect of an unanalysed callee decides the outcome.
var contract = map[string]bool{"unmodelled_callee": true, "dynamic_call": true}

// SiteClass is the classification of one allocation site.
type SiteClass struct {
	ID       string `json:"id"`
	Function string `json:"function"`
	Position string `json:"position,omitempty"`
	Package  string `json:"package"`
	Module   string `json:"module,omitempty"`
	Version  string `json:"module_version,omitempty"`
	Origin   string `json:"origin"` // load.OriginApplication / OriginStdlib / OriginThirdParty
	Class    string `json:"class"`
	// Packages are the packages the traced lifetime touches.
	Packages []string `json:"packages"`
	// Blockers are the distinct blocker codes behind the class.
	Blockers []string `json:"blockers,omitempty"`
	// CheckerAccepted: the analyser's own checker accepted a release point.
	// Classification alone never implies this.
	CheckerAccepted bool `json:"checker_accepted"`
	// IndependentlyChecked is always false: nothing outside the analyser's
	// own flow facts examines the release point.
	IndependentlyChecked bool `json:"independently_checked"`
	// ProvenSafe has the value of CheckerAccepted. The name overstates it.
	//
	// Deprecated: read CheckerAccepted. The proven_safe key is removed in the
	// first tagged release (LIMITATIONS §17).
	ProvenSafe bool `json:"proven_safe"`
	// ConditionalOn lists the explicit contracts the trace relied on; such
	// a site is never counted as unconditionally eligible.
	ConditionalOn []string `json:"conditional_on,omitempty"`
	// Bounded: the traced lifetime met no blocker, so where the value dies
	// is established even if no release point was proven.
	Bounded bool `json:"bounded"`
}

// Classify classifies every allocation site in the graph.
func Classify(g *flow.Graph, sums effects.Summaries) []SiteClass {
	var out []SiteClass
	for _, site := range g.AllocSites() {
		out = append(out, classify(g, site, sums))
	}
	return out
}

func classify(g *flow.Graph, site *flow.AllocSite, sums effects.Summaries) SiteClass {
	pkg := pkgOf(site.Function)
	o := g.Prog.OriginOf(pkg)
	sc := SiteClass{ID: site.ID, Function: site.Function.String(), Position: site.Position, Package: pkg,
		Module: o.Module, Version: o.Version, Origin: o.Class}
	tr := g.TraceFrom(site, map[ssa.Value][]string{site.Value: {"alloc " + site.Object}}, flow.DeepMode)
	verdict := check.Check(g, site, tr, sums)
	sc.CheckerAccepted = verdict.Candidate && verdict.Release != nil
	sc.ProvenSafe = sc.CheckerAccepted
	sc.Bounded = len(verdict.Blockers) == 0
	seenContract := map[string]bool{}
	for _, c := range tr.Contracts {
		k := fmt.Sprintf("%s arg%d [%s: %s]", c.Callee, c.ArgIndex, c.Evidence, c.Source)
		if !seenContract[k] {
			seenContract[k] = true
			sc.ConditionalOn = append(sc.ConditionalOn, k)
		}
	}
	sort.Strings(sc.ConditionalOn)

	touched := map[string]bool{pkg: true}
	touch := func(fn *ssa.Function) {
		if p := pkgOf(fn); p != "" {
			touched[p] = true
		}
	}
	for v := range tr.Values {
		if p, ok := v.(interface{ Parent() *ssa.Function }); ok {
			touch(p.Parent())
		}
	}
	for _, a := range tr.Accesses {
		touch(a.Func)
	}
	for _, r := range tr.Returns {
		touch(r.Func)
	}
	for _, e := range tr.Edges {
		touch(e.Caller)
		touch(e.Callee)
	}
	retained, needsContract := false, false
	retainedOutside := false
	codes := map[string]bool{}
	for _, b := range verdict.Blockers {
		codes[b.Code] = true
		touch(b.Func)
		switch {
		case retention[b.Code]:
			retained = true
			if pkgOf(b.Func) != pkg {
				retainedOutside = true
			}
		case contract[b.Code]:
			needsContract = true
		}
	}
	for p := range touched {
		sc.Packages = append(sc.Packages, p)
	}
	sort.Strings(sc.Packages)
	for c := range codes {
		sc.Blockers = append(sc.Blockers, c)
	}
	sort.Strings(sc.Blockers)

	returned := false
	for _, r := range tr.Returns {
		if r.Func == site.Function {
			returned = true
		}
	}
	switch {
	case o.Class == load.OriginApplication:
		sc.Class = Application
	case retained && retainedOutside:
		sc.Class = CrossBoundaryLifetime
	case retained:
		sc.Class = NonTransformable
	case needsContract:
		sc.Class = ContractDependent
	case len(verdict.Blockers) > 0:
		sc.Class = NonTransformable // unsupported pattern (append, builtin, deferred use, limits)
	case returned && len(touched) > 1:
		sc.Class = CallerTransformable
	default:
		sc.Class = DependencyTransformable
	}
	return sc
}

func pkgOf(fn *ssa.Function) string {
	for f := fn; f != nil; f = f.Origin() {
		if f.Pkg != nil && f.Pkg.Pkg != nil {
			return f.Pkg.Pkg.Path()
		}
	}
	return ""
}

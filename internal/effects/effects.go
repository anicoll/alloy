// Package effects computes per-function summaries: for each parameter,
// whether it is read, written, returned, retained, spawned, sent by
// reference or captured; and for each result, whether it is fresh
// (allocated inside the function) or derived from a parameter.
//
// Summaries are computed from intra-procedural provenance walks
// (flow.LocalMode) iterated to a fixed point over call edges. Anything
// the walker could not classify makes the summary conservative:
// retained=true and Known=false. Missing/dynamic callees are unknown.
package effects

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/summary"
)

// ParamSummary summarises one parameter's tracked behaviour.
type ParamSummary struct {
	Index         int    `json:"index"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	IsPointer     bool   `json:"is_pointer"`
	Read          bool   `json:"read,omitempty"`
	Written       bool   `json:"written,omitempty"`
	Returned      bool   `json:"returned,omitempty"`
	Retained      bool   `json:"retained,omitempty"`
	Spawned       bool   `json:"spawned,omitempty"`
	SentReference bool   `json:"sent_reference,omitempty"`
	Captured      bool   `json:"captured,omitempty"`
	// Published: the argument is stored into a global (GlobalPublished),
	// through another parameter (StoredIntoParam), or into a map or
	// interface value (Boxed). Retained is also set for each.
	GlobalPublished bool `json:"global_published,omitempty"`
	StoredIntoParam bool `json:"stored_into_param,omitempty"`
	Boxed           bool `json:"boxed,omitempty"`
	// PanicExit: the argument may be carried out of the function as a panic value.
	PanicExit bool `json:"panic_exit,omitempty"`
}

// Evidence on a Summary uses the summary package's vocabulary (issue #45
// §4): this package only produces EvidenceInferredStatic (derived from the
// function body) and summary.EvidenceUnknown (no body). Contracts and audited
// summaries are layered on top by callers and are never inferred from a
// function's name.

// Summary is the effect summary for one function.
type Summary struct {
	Function          string         `json:"function"`
	Params            []ParamSummary `json:"params,omitempty"`
	ReturnsFresh      bool           `json:"returns_fresh,omitempty"`
	ReturnsFreshSites []string       `json:"returns_fresh_sites,omitempty"`
	// ReturnsFreshResults lists the result indices a fresh allocation of
	// this function can reach (ReturnsFresh alone does not say which).
	ReturnsFreshResults []int `json:"returns_fresh_results,omitempty"`
	// ReturnsFromParam maps result index -> parameter indices it may derive from.
	ReturnsFromParam map[int][]int `json:"returns_from_param,omitempty"`
	// ReturnsAddress has the results of ReturnsFromParam that may be the address
	// of memory that holds the parameter, not the parameter itself: result index
	// -> parameter index -> how many loads may still yield it (flow.Trace.Loads).
	ReturnsAddress map[int]map[int]int `json:"returns_address,omitempty"`
	// Evidence says where the summary comes from.
	Evidence summary.Evidence `json:"evidence"`
	// RelyingOn lists the contracts (callee and evidence class) this
	// summary's conclusions rest on, directly or through callees. A
	// non-empty list makes the summary conditional: it is only as sound
	// as those assumptions.
	RelyingOn      []string `json:"relying_on,omitempty"`
	Known          bool     `json:"known"`
	UnknownReasons []string `json:"unknown_reasons,omitempty"`
}

// RetainedParam reports whether param i is retained by callee summaries.
func (s *Summary) RetainedParam(i int) bool {
	return s != nil && i >= 0 && i < len(s.Params) && s.Params[i].Retained
}

// SpawnedParam reports whether param i is spawned by this function.
func (s *Summary) SpawnedParam(i int) bool {
	return s != nil && i >= 0 && i < len(s.Params) && s.Params[i].Spawned
}

// ReturnsArgAsResult reports whether argIdx may flow to resultIdx.
func (s *Summary) ReturnsArgAsResult(resultIdx, argIdx int) bool {
	if s == nil {
		return false
	}
	for _, a := range s.ReturnsFromParam[resultIdx] {
		if a == argIdx {
			return true
		}
	}
	return false
}

// ResultLoads is the number of loads through result resultIdx that may still
// yield argument argIdx, if the result comes from it. It is 0 if the result can
// only be the argument, a part of it, or something reached through it.
func (s *Summary) ResultLoads(resultIdx, argIdx int) int {
	return s.ReturnsAddress[resultIdx][argIdx]
}

// Summaries maps functions in scope to their summaries.
type Summaries map[*ssa.Function]*Summary

// maxRounds ends the iteration of ComputeAll and computeGroup, which need not
// reach a fixed point. Stopping early is safe for each parameter by itself, and
// no other summary is given up for one that has not settled.
//
// It starts with every function unknown, and a parameter that is passed to an
// unknown function counts as retained. So what a summary says of a parameter
// that is not retained rests only on callees that were known a round before. A
// function is known only if all it calls was, so by induction those callees lead
// to no recursion, were final when they became known, and stay as they are. A
// recursion never becomes known: whatever still changes in it, results and
// numbers of loads included, belongs to parameters that count as retained.
const maxRounds = 12

// ComputeAll iterates summaries for at most maxRounds rounds.
func ComputeAll(g *flow.Graph) Summaries {
	out := Summaries{}
	for _, fn := range g.Functions {
		out[fn] = &Summary{Function: fn.String(), Evidence: summary.EvidenceUnknown, Known: false, UnknownReasons: []string{"not yet analysed"}}
	}
	for round := 0; round < maxRounds; round++ {
		next := Summaries{}
		for _, fn := range g.Functions {
			next[fn] = computeOne(g, fn, out)
		}
		if summariesEqual(out, next) {
			return next
		}
		out = next
	}
	return out
}

func summariesEqual(a, b Summaries) bool {
	if len(a) != len(b) {
		return false
	}
	for fn, sa := range a {
		sb, ok := b[fn]
		if !ok {
			return false
		}
		ja, _ := json.Marshal(sa)
		jb, _ := json.Marshal(sb)
		if string(ja) != string(jb) {
			return false
		}
	}
	return true
}

var retainedCodes = map[string]bool{
	"store_escape": true, "store_to_map": true, "interface_box": true,
	"panic_escape": true, "closure_capture_escape": true,
	"returned_to_unknown_caller": true,
}

var unknownCodes = map[string]bool{
	"unmodelled_use": true, "unmodelled_builtin": true, "unmodelled_callee": true,
	"dynamic_call": true, "append_may_replace": true, "analysis_limit_exceeded": true,
	"deferred_use": true, "select_participation": true,
	flow.ReferenceToInteger: true, flow.UnsafeConversion: true,
}

// understood reports whether this package knows what a blocker of the trace
// says about a value. Any other code counts as unknown.
func understood(code string) bool {
	return retainedCodes[code] || unknownCodes[code] || code == "channel_reference_transfer" || code == "prints_reference"
}

func computeOne(g *flow.Graph, fn *ssa.Function, prev Summaries) *Summary {
	sum := &Summary{Function: fn.String(), Known: true, Evidence: summary.EvidenceInferredStatic}
	if g.DropsSummary(fn) {
		for i, p := range fn.Params {
			sum.Params = append(sum.Params, ParamSummary{Index: i, Name: p.Name(), Type: p.Type().String(), IsPointer: flow.TypeHasPointer(p.Type()), Read: true})
		}
		return sum
	}
	if len(fn.Blocks) == 0 {
		sum.Known = false
		sum.Evidence = summary.EvidenceUnknown
		sum.UnknownReasons = append(sum.UnknownReasons, "missing_body")
		return sum
	}
	unknown := map[string]bool{}
	addUnknown := func(code string) {
		if !unknown[code] {
			unknown[code] = true
			sum.UnknownReasons = append(sum.UnknownReasons, code)
		}
		sum.Known = false
	}

	// calleeSummary is prev[callee], or, for an unanalysed callee, a
	// summary synthesised from an explicit contract. Reliance on a
	// contract is recorded, never silent.
	rely := map[string]bool{}
	calleeSummary := func(callee *ssa.Function, argIdx int) *Summary {
		if callee == nil {
			return nil
		}
		cs := prev[callee]
		if cs == nil && argIdx >= 0 {
			if eff, ok := g.Prog.Contracts.Lookup(callee.String(), argIdx); ok && eff.NonRetaining() && eff.Evidence != summary.EvidenceUnknown {
				cs = &Summary{Function: callee.String(), Evidence: eff.Evidence, Known: true, Params: make([]ParamSummary, max(len(callee.Params), argIdx+1))} // a bodiless callee has no SSA params
				cs.Params[argIdx] = ParamSummary{Index: argIdx, Read: eff.Read || eff.Write, Written: eff.Write}
				cs.RelyingOn = []string{callee.String() + " [" + string(eff.Evidence) + ": " + eff.Source + "]"}
			}
		}
		if cs != nil {
			for _, r := range cs.RelyingOn {
				rely[r] = true
			}
		}
		return cs
	}

	// Fresh returns: local walk from each allocation site in fn.
	for _, site := range g.AllocSitesIn(fn) {
		tr := g.TraceFrom(site, map[ssa.Value][]string{site.Value: {"alloc " + site.Object}}, flow.LocalMode)
		for _, b := range tr.Blockers {
			if unknownCodes[b.Code] || !understood(b.Code) {
				addUnknown(b.Code)
			}
			if retainedCodes[b.Code] {
				addUnknown("retained_alloc:" + b.Code)
			}
		}
		for _, r := range tr.Returns {
			dup := false
			for _, x := range sum.ReturnsFreshResults {
				dup = dup || x == r.ResultIndex
			}
			if !dup {
				sum.ReturnsFreshResults = append(sum.ReturnsFreshResults, r.ResultIndex)
			}
		}
		if len(tr.Returns) > 0 {
			sum.ReturnsFresh = true
			sum.ReturnsFreshSites = append(sum.ReturnsFreshSites, site.ID)
		}
		// A locally-allocated value passed onward may still be retained
		// by the callee; the per-site deep trace (lifetime) decides that.
		// Record retention unknowns from call edges too.
		for _, e := range tr.Edges {
			if cs := calleeSummary(e.Callee, e.ArgIndex); cs == nil || !cs.Known {
				if e.Callee != nil {
					addUnknown("callee_unknown:" + e.Callee.String())
				}
			} else if cs.RetainedParam(e.ArgIndex) {
				addUnknown("retained_by_callee:" + e.Callee.String())
			}
		}
	}

	// Parameter summaries.
	sum.Params = make([]ParamSummary, len(fn.Params))
	for i, p := range fn.Params {
		ps := ParamSummary{Index: i, Name: p.Name(), Type: p.Type().String(), IsPointer: flow.TypeHasPointer(p.Type())}
		if !ps.IsPointer {
			sum.Params[i] = ps
			continue
		}
		tr := traceParam(g, fn, p, i, prev, addUnknown)
		for _, a := range tr.Accesses {
			switch a.Kind {
			case "load_scalar", "load_ref", "recv":
				ps.Read = true
			case "store_elem", "write_through":
				ps.Read = true
				ps.Written = true
			}
		}
		for _, r := range tr.Returns {
			ps.Returned = true
			if sum.ReturnsFromParam == nil {
				sum.ReturnsFromParam = map[int][]int{}
			}
			if n := tr.Loads(r.Value); n > sum.ResultLoads(r.ResultIndex, i) {
				if sum.ReturnsAddress == nil {
					sum.ReturnsAddress = map[int]map[int]int{}
				}
				if sum.ReturnsAddress[r.ResultIndex] == nil {
					sum.ReturnsAddress[r.ResultIndex] = map[int]int{}
				}
				sum.ReturnsAddress[r.ResultIndex][i] = n
			}
			found := false
			for _, x := range sum.ReturnsFromParam[r.ResultIndex] {
				if x == i {
					found = true
				}
			}
			if !found {
				sum.ReturnsFromParam[r.ResultIndex] = append(sum.ReturnsFromParam[r.ResultIndex], i)
			}
		}
		if len(tr.Captures) > 0 {
			ps.Captured = true
			ps.Retained = true
		}
		for _, b := range tr.Blockers {
			if retainedCodes[b.Code] {
				ps.Retained = true
			}
			switch b.Code {
			case "store_escape":
				switch {
				case strings.Contains(b.Detail, "into a global"):
					ps.GlobalPublished = true
				case strings.Contains(b.Detail, "through a parameter"):
					ps.StoredIntoParam = true
				}
			case "store_to_map":
				ps.StoredIntoParam = true
			case "interface_box":
				ps.Boxed = true
			case "panic_escape":
				ps.PanicExit = true
			}
			if unknownCodes[b.Code] || !understood(b.Code) {
				ps.Retained = true
				addUnknown(b.Code)
			}
			if b.Code == "channel_reference_transfer" {
				ps.SentReference = true
				ps.Retained = true
			}
			if b.Code == "prints_reference" {
				ps.Retained = true
				addUnknown(b.Code)
			}
		}
		// Call edges: apply previous-round callee summaries.
		for _, e := range tr.Edges {
			if e.Kind == "go" {
				ps.Spawned = true
			}
			cs := calleeSummary(e.Callee, e.ArgIndex)
			if e.Callee == nil {
				if e.ArgIndex >= 0 {
					ps.Retained = true
					addUnknown("dynamic_or_unknown_callee")
				}
				continue
			}
			if cs == nil || !cs.Known {
				ps.Retained = true
				addUnknown("callee_unknown:" + e.Callee.String())
				continue
			}
			if cs.RetainedParam(e.ArgIndex) {
				ps.Retained = true
			}
			if cs.SpawnedParam(e.ArgIndex) {
				ps.Spawned = true
			}
			if cs.SentReferenceParam(e.ArgIndex) {
				ps.SentReference = true
				ps.Retained = true
			}
		}
		sum.Params[i] = ps
	}
	for r := range rely {
		sum.RelyingOn = append(sum.RelyingOn, r)
	}
	sort.Strings(sum.RelyingOn)
	sort.Ints(sum.ReturnsFreshResults)
	if len(sum.UnknownReasons) > 1 {
		sort.Strings(sum.UnknownReasons)
	}
	if sum.Known && len(sum.UnknownReasons) > 0 {
		sum.Known = false
	}
	return sum
}

// SentReferenceParam reports whether param i is sent by reference.
func (s *Summary) SentReferenceParam(i int) bool {
	return s != nil && i >= 0 && i < len(s.Params) && s.Params[i].SentReference
}

// traceParam walks p locally, expanding starts with call results that a
// previous-round callee summary says derive from the tracked argument.
func traceParam(g *flow.Graph, fn *ssa.Function, p *ssa.Parameter, idx int, prev Summaries, addUnknown func(string)) *flow.Trace {
	starts := map[ssa.Value][]string{p: {fmt.Sprintf("arg%d %s", idx, p.Name())}}
	var tr *flow.Trace
	// Iterate to a true fixpoint: starts only grows and is bounded by the
	// SSA values in the program, so this terminates. Stopping early would
	// silently lose whatever the last-added alias retains.
	for {
		tr = g.TraceFrom(nil, starts, flow.LocalMode)
		added := false
		for _, e := range tr.Edges {
			if e.Kind != "call" || e.Callee == nil || e.ArgIndex < 0 {
				continue
			}
			cs := prev[e.Callee]
			if cs == nil {
				continue
			}
			for _, resultIdx := range slices.Sorted(maps.Keys(cs.ReturnsFromParam)) {
				if !cs.ReturnsArgAsResult(resultIdx, e.ArgIndex) {
					continue
				}
				if rv := g.ResultValue(e.Instr, resultIdx); rv != nil {
					if _, ok := starts[rv]; !ok {
						starts[rv] = []string{fmt.Sprintf("arg%d via %s result%d", idx, e.Callee.String(), resultIdx)}
						added = true
					}
				}
			}
		}
		if !added {
			break
		}
	}
	for _, e := range tr.Edges {
		cs := prev[e.Callee]
		if e.Kind != "call" || cs == nil {
			continue
		}
		for _, r := range slices.Sorted(maps.Keys(cs.ReturnsFromParam)) {
			if rv := g.ResultValue(e.Instr, r); rv != nil && cs.ReturnsArgAsResult(r, e.ArgIndex) {
				tr.AddResult(e.Value, rv, cs.ResultLoads(r, e.ArgIndex))
			}
		}
	}
	return tr
}

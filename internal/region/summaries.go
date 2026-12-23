package region

import (
	"maps"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
)

const (
	// via is the end of the detail of an escape through a variable.
	via = " (via variable cell)"
	// recursion is the detail of an escape that is assumed, not seen.
	recursion = "passed on in a recursion, which is not followed to its end"
)

// freshInfo says which results of a function are fresh allocations of that
// function and which are derived from parameters. It is computed by this
// analysis itself (the general effect summaries stay unknown for any
// function that stores into its own allocations).
type freshInfo struct {
	fresh  map[int]bool
	params map[int][]int
	// holds lists the parameters that are not the result but can be loaded
	// through it, such as v for the address of a local variable that holds v.
	holds map[int][]int
	// esc lists, per parameter, how the function lets the argument leave
	// its own activation (other than returning it).
	esc map[int][]escape
	// stores[{i,j}]: parameter i is stored into storage reachable from j.
	stores map[[2]int]bool
	// heldStores is stores for a parameter that the stored value leads to.
	heldStores map[[2]int]bool
	// freshStores[j]: the function stores its own fresh allocations into
	// storage reachable from parameter j.
	freshStores map[int]bool
	// other holds the results that may also refer to storage that is neither
	// fresh nor a parameter's: a package variable, a captured one, the result
	// of an unknown call.
	other map[int]bool

	// While a recursion is summarised, open and openResults are what is still
	// assumed about it: parameters that may leave in a way nobody has seen, and
	// results that may be anything. A settled summary has none.
	open, openResults map[int]bool
	settled           bool
}

// summarise computes the summary of every function, callees first. Functions
// that call each other in a cycle are summarised together, by settle.
func summarise(g *flow.Graph, sums effects.Summaries) map[*ssa.Function]*freshInfo {
	info := map[*ssa.Function]*freshInfo{}
	for _, group := range callGroups(g) {
		if fn := group[0]; len(group) == 1 && !slices.Contains(staticCallees(fn), fn) {
			fi := summaryOf(g, fn, sums, info)
			fi.settled = true
			info[fn] = fi
			continue
		}
		settle(g, group, sums, info)
	}
	return info
}

func summaryOf(g *flow.Graph, fn *ssa.Function, sums effects.Summaries, info map[*ssa.Function]*freshInfo) *freshInfo {
	fa := newFuncAnalysis(g, fn, sums, info)
	fa.run()
	return fa.freshResults()
}

// settle summarises functions that call each other in a cycle. A summary has
// two parts, and each moves in one direction only:
//
//   - what was seen (fresh, other, params, holds, esc, stores, heldStores,
//     freshStores) starts empty and only grows: join adds what a new analysis
//     of the function finds and takes nothing away. When nothing is added any
//     more, the summaries cover everything that the functions do with each
//     other's summaries, for a recursion of any depth.
//   - what is assumed (open, openResults) starts with every parameter and every
//     result and only shrinks. It is not needed for the first part to be right.
//     It keeps what a recursion passes on to itself declined, and lets go of a
//     parameter that takes no part in a cycle. It shrinks once the first part
//     is complete, so that what is left does not depend on the order in which
//     the functions are looked at.
//
// This ends. Every pass but the last of each phase adds a fact or drops an
// assumption, and both are finite: with P parameters and R results in the
// group there are at most 2R + 2RP + 2P² + P facts besides the escapes, and
// P + R assumptions. The escapes of a parameter differ in kind and reason
// (addReason). A reason is the text of one instruction in the program without
// the callees that it came through, so there are at most as many as
// instructions. No round limit is needed, and nothing is ever discarded.
func settle(g *flow.Graph, group []*ssa.Function, sums effects.Summaries, info map[*ssa.Function]*freshInfo) {
	callers := map[*ssa.Function][]*ssa.Function{}
	for _, fn := range group {
		fi := &freshInfo{
			fresh: map[int]bool{}, other: map[int]bool{}, params: map[int][]int{}, holds: map[int][]int{}, esc: map[int][]escape{},
			stores: map[[2]int]bool{}, heldStores: map[[2]int]bool{}, freshStores: map[int]bool{},
			open: map[int]bool{}, openResults: map[int]bool{},
		}
		for i := range fn.Params {
			fi.open[i] = true
		}
		for i := range fn.Signature.Results().Len() {
			fi.openResults[i] = true
		}
		info[fn] = fi
		for _, callee := range staticCallees(fn) {
			callers[callee] = append(callers[callee], fn)
		}
	}
	for _, shrink := range []bool{false, true} {
		due := map[*ssa.Function]bool{}
		for _, fn := range group {
			due[fn] = true
		}
		for len(due) > 0 {
			for _, fn := range group {
				if !due[fn] {
					continue
				}
				delete(due, fn)
				next := summaryOf(g, fn, sums, info)
				changed := info[fn].join(next)
				if shrink {
					changed = keepOnly(info[fn].open, next.open) || changed
					changed = keepOnly(info[fn].openResults, next.openResults) || changed
				}
				if changed {
					for _, c := range callers[fn] {
						due[c] = true
					}
				}
			}
		}
	}
	for _, fn := range group {
		fi := info[fn]
		for _, i := range slices.Sorted(maps.Keys(fi.open)) {
			fi.esc[i] = append(fi.esc[i], escape{kind: escUnknown, detail: recursion})
		}
		for i := range fi.openResults {
			fi.other[i] = true
		}
		fi.open, fi.openResults, fi.settled = nil, nil, true
	}
}

// join adds what was seen in b to a and reports whether that was new.
func (a *freshInfo) join(b *freshInfo) bool {
	changed := false
	for _, m := range []struct{ to, from map[int]bool }{{a.fresh, b.fresh}, {a.other, b.other}, {a.freshStores, b.freshStores}} {
		changed = union(m.to, m.from) || changed
	}
	changed = union(a.stores, b.stores) || changed
	changed = union(a.heldStores, b.heldStores) || changed
	for _, m := range []struct{ to, from map[int][]int }{{a.params, b.params}, {a.holds, b.holds}} {
		for r, ps := range m.from {
			for _, p := range ps {
				if !slices.Contains(m.to[r], p) {
					m.to[r] = append(m.to[r], p)
					changed = true
				}
			}
			sort.Ints(m.to[r])
		}
	}
	for i, es := range b.esc {
		for _, e := range es {
			with, added := addReason(a.esc[i], e)
			a.esc[i] = with
			changed = changed || added
		}
	}
	return changed
}

func union[K comparable](to, from map[K]bool) bool {
	n := len(to)
	maps.Copy(to, from)
	return len(to) > n
}

// keepOnly removes from s what is not in other and reports whether it did.
func keepOnly(s, other map[int]bool) bool {
	n := len(s)
	maps.DeleteFunc(s, func(i int, _ bool) bool { return !other[i] })
	return len(s) < n
}

// addReason adds e to es unless one of the same kind and reason is there. The
// chain of callees that it came through does not count, nor does a variable on
// the way: a recursion lengthens the one and changes the other from pass to
// pass, and the summaries would never settle.
func addReason(es []escape, e escape) ([]escape, bool) {
	for _, x := range es {
		if x.kind == e.kind && reason(x.detail) == reason(e.detail) {
			return es, false
		}
	}
	return append(es, e), true
}

// reason drops the "callee f: " prefixes and the via suffix of a detail.
func reason(detail string) string {
	detail = strings.TrimSuffix(detail, via)
	for strings.HasPrefix(detail, "callee ") {
		_, rest, ok := strings.Cut(detail, ": ")
		if !ok {
			break
		}
		detail = rest
	}
	return detail
}

// callGroups returns the functions of g that have a body, callees before their
// callers, with those that call each other in a cycle in one group. Only static
// calls count: summaries are used for no others.
func callGroups(g *flow.Graph) [][]*ssa.Function {
	type state struct {
		index, low int
		on         bool
	}
	states := map[*ssa.Function]*state{}
	in := map[*ssa.Function]bool{}
	for _, fn := range g.Functions {
		in[fn] = fn.Blocks != nil
	}
	var stack []*ssa.Function
	var out [][]*ssa.Function
	var visit func(fn *ssa.Function) *state
	visit = func(fn *ssa.Function) *state {
		s := &state{index: len(states), low: len(states), on: true}
		states[fn] = s
		stack = append(stack, fn)
		for _, c := range staticCallees(fn) {
			if !in[c] {
				continue
			}
			if t := states[c]; t == nil {
				s.low = min(s.low, visit(c).low)
			} else if t.on {
				s.low = min(s.low, t.index)
			}
		}
		if s.low == s.index {
			at := slices.Index(stack, fn)
			group := slices.Clone(stack[at:])
			stack = stack[:at]
			for _, m := range group {
				states[m].on = false
			}
			out = append(out, group)
		}
		return s
	}
	for _, fn := range g.Functions {
		if in[fn] && states[fn] == nil {
			visit(fn)
		}
	}
	return out
}

// staticCallees returns the functions that fn calls by name, each once.
func staticCallees(fn *ssa.Function) []*ssa.Function {
	var out []*ssa.Function
	seen := map[*ssa.Function]bool{}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			if c, ok := ins.(ssa.CallInstruction); ok {
				if callee := c.Common().StaticCallee(); callee != nil && !seen[callee] {
					seen[callee] = true
					out = append(out, callee)
				}
			}
		}
	}
	return out
}

// freshResults derives the function's freshInfo from its returns.
func (fa *funcAnalysis) freshResults() *freshInfo {
	fi := &freshInfo{fresh: map[int]bool{}, other: map[int]bool{}, params: map[int][]int{}, holds: map[int][]int{}, esc: fa.pesc, stores: fa.pstores, heldStores: fa.pheld, freshStores: fa.pfresh, open: fa.popen, openResults: map[int]bool{}}
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			ret, ok := ins.(*ssa.Return)
			if !ok {
				continue
			}
			for idx, r := range ret.Results {
				for n := range fa.pts[r] {
					for _, e := range n.esc {
						switch {
						case e.kind == escReturned:
						case e.open:
							fi.openResults[idx] = true
						default:
							fi.other[idx] = true // others can reach it as well
						}
					}
					switch {
					case n.cell:
					case n.external && n.param > 0:
						fi.params[idx] = appendUniq(fi.params[idx], n.param-1)
					case n.open:
						fi.openResults[idx] = true
					case n.external:
						fi.other[idx] = true
					default:
						fi.fresh[idx] = true
					}
				}
				for n := range reach(fa.pts[r]) {
					if n.param > 0 && !has(fa.pts[r], n) {
						fi.holds[idx] = appendUniq(fi.holds[idx], n.param-1)
					}
				}
			}
		}
	}
	for k := range fi.params {
		sort.Ints(fi.params[k])
	}
	for k := range fi.holds {
		sort.Ints(fi.holds[k])
	}
	return fi
}

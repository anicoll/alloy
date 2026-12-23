package region

import (
	"maps"
	"slices"
	"sort"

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
	// stores[{i,j}]: parameter i is stored into storage reachable from j, which
	// may be i itself.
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

	// otherHeld holds the results that are new but lead to such storage.
	otherHeld map[int]bool
	// shared holds the results that lead to memory of the function to which
	// another result or an argument leads as well.
	shared map[int]bool
	// otherStores[j]: the function stores a reference to storage that others can
	// reach, or a new allocation that leads there, into storage reachable from j.
	otherStores map[int]bool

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
		settle(g, group, sums, info, mostChanges(group, info))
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
//   - what was seen (all fields but the next two) starts empty and only grows:
//     join adds what a new analysis of the function finds and takes nothing
//     away. When nothing is added any more, the summaries hold for a recursion
//     of any depth, as far as the analysis of one function is right about what
//     it does with the summaries of others.
//   - what is assumed (open, openResults) starts with every parameter and every
//     result and only shrinks. It is not needed for the first part to be right.
//     It keeps what a recursion passes on to itself declined, and lets go of a
//     parameter that takes no part in a cycle. It shrinks once the first part
//     is complete, so that what is left does not depend on the order in which
//     the functions are looked at.
//
// This ends. Every pass but the last of each phase adds a fact or drops an
// assumption, and there are finitely many of both (mostChanges). A fact is a
// pair of a kind and of parameters, results or the root of an escape, all of
// which the program text gives. None is made from another summary: the text that
// a report shows grows with every call on the way, but nothing compares it.
//
// limit is the number of changes after which settle gives up and says of every
// function that it may do anything. No program gets there: it is for a mistake
// in the argument above.
func settle(g *flow.Graph, group []*ssa.Function, sums effects.Summaries, info map[*ssa.Function]*freshInfo, limit int) {
	callers := map[*ssa.Function][]*ssa.Function{}
	for _, fn := range group {
		fi := newFreshInfo()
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
					if limit--; limit < 0 {
						for _, fn := range group {
							info[fn] = anything(fn)
						}
						return
					}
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
			fi.esc[i] = append(fi.esc[i], escape{kind: escUnknown, detail: recursion, root: recursion})
		}
		for i := range fi.openResults {
			fi.other[i] = true
		}
		fi.open, fi.openResults, fi.settled = nil, nil, true
	}
}

// mostChanges is how often the summaries of a group can change. For a function
// with P parameters and R results there are 4R + 2RP + 2P² + 2P facts besides
// the escapes and P + R assumptions. An escape is one of a parameter and a
// root. A root is the text that an instruction of the group has for one of its
// operands, for itself or for what it calls, the name of a parameter or of a
// captured variable, one of a few fixed texts, or in the summary of a function
// outside the group.
func mostChanges(group []*ssa.Function, info map[*ssa.Function]*freshInfo) int {
	params, results, facts, roots := 0, 0, 0, 16
	for _, fn := range group {
		p, r := len(fn.Params), fn.Signature.Results().Len()
		params, results = params+p, results+r
		facts += 4*r + 2*r*p + 2*p*p + 2*p
		roots += p + len(fn.FreeVars)
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				roots += 4 + len(ins.Operands(nil))
			}
		}
		for _, callee := range staticCallees(fn) {
			if fi := info[callee]; fi != nil {
				for _, es := range fi.esc {
					roots += len(es)
				}
			}
		}
	}
	return facts + params*roots + params + results
}

// anything is the summary of a function that may do whatever a function can do.
func anything(fn *ssa.Function) *freshInfo {
	fi := newFreshInfo()
	fi.settled = true
	for r := range fn.Signature.Results().Len() {
		fi.fresh[r], fi.other[r], fi.otherHeld[r], fi.shared[r] = true, true, true, true
		for p := range fn.Params {
			fi.params[r] = append(fi.params[r], p)
			fi.holds[r] = append(fi.holds[r], p)
		}
	}
	for p := range fn.Params {
		fi.esc[p] = []escape{{kind: escUnknown, detail: recursion, root: recursion}}
		fi.freshStores[p], fi.otherStores[p] = true, true
		for q := range fn.Params {
			fi.stores[[2]int{p, q}], fi.heldStores[[2]int{p, q}] = true, true
		}
	}
	return fi
}

// join adds what was seen in b to a and reports whether that was new.
func (a *freshInfo) join(b *freshInfo) bool {
	changed := false
	for _, m := range []struct{ to, from map[int]bool }{
		{a.fresh, b.fresh}, {a.other, b.other}, {a.otherHeld, b.otherHeld}, {a.shared, b.shared}, {a.freshStores, b.freshStores}, {a.otherStores, b.otherStores},
	} {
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
		if x.kind == e.kind && x.root == e.root {
			return es, false
		}
	}
	return append(es, e), true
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
	fi := newFreshInfo()
	fi.esc, fi.stores, fi.heldStores, fi.freshStores, fi.otherStores, fi.open = fa.pesc, fa.pstores, fa.pheld, fa.pfresh, fa.pother, fa.popen
	results := make([]nset, fa.fn.Signature.Results().Len())
	for idx := range results {
		results[idx] = nset{}
	}
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			if ret, ok := ins.(*ssa.Return); ok {
				for idx, r := range ret.Results {
					results[idx].addAll(fa.pts[r])
				}
			}
		}
	}
	passed := within(fa.passed)
	ways := map[*node]int{} // how many results lead to a node
	leads := make([]nset, len(results))
	for idx, set := range results {
		own, param := nset{}, false
		for n := range set {
			param = param || n.param > 0
		}
		for n := range set {
			// Loaded through a parameter it is what the function stored there,
			// and shared says so: nothing new, and for the caller to judge.
			loaded := param && has(fa.passed, n)
			if !n.external {
				own.add(n)
			}
			for _, e := range n.esc {
				switch {
				case e.kind == escReturned, e.stored && loaded:
				case e.open:
					fi.openResults[idx] = true
				default:
					fi.other[idx] = true // others can reach it as well
				}
			}
			if has(fa.public, n) {
				fi.other[idx] = true
			}
			switch {
			case n.cell, loaded:
			case n.external && n.param > 0:
				fi.params[idx] = append(fi.params[idx], n.param-1)
			case n.open:
				fi.openResults[idx] = true
			case n.external:
				fi.other[idx] = true
			default:
				fi.fresh[idx] = true
			}
		}
		for n := range reach(set) {
			if n.param > 0 && !has(set, n) {
				fi.holds[idx] = append(fi.holds[idx], n.param-1)
			}
		}
		leads[idx] = within(own)
		for n := range leads[idx] {
			if n.external {
				fi.otherHeld[idx] = fi.otherHeld[idx] || n.param == 0 && !n.open
				continue
			}
			ways[n]++
			fi.otherHeld[idx] = fi.otherHeld[idx] || has(fa.public, n)
		}
		sort.Ints(fi.params[idx])
		sort.Ints(fi.holds[idx])
	}
	for idx := range results {
		for n := range leads[idx] {
			if !n.external && (ways[n] > 1 || has(passed, n)) {
				fi.shared[idx] = true
			}
		}
	}
	return fi
}

func newFreshInfo() *freshInfo {
	return &freshInfo{
		fresh: map[int]bool{}, other: map[int]bool{}, otherHeld: map[int]bool{}, shared: map[int]bool{},
		params: map[int][]int{}, holds: map[int][]int{}, esc: map[int][]escape{},
		stores: map[[2]int]bool{}, heldStores: map[[2]int]bool{}, freshStores: map[int]bool{}, otherStores: map[int]bool{},
		open: map[int]bool{}, openResults: map[int]bool{},
	}
}

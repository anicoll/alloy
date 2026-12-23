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
//
// It names what belongs to a parameter by its place (itself, behind).
type freshInfo struct {
	fresh map[int]bool
	// params lists what a result may refer to of the parameters.
	params map[int][]int
	// holds lists the parameters that are not the result but can be loaded
	// through it, such as v for the address of a local variable that holds v.
	holds map[int][]int
	// esc lists, per place, how the function lets what is there leave
	// its own activation (other than returning it).
	esc map[int][]escape
	// stores[{i,j}]: what is at place i is stored at place j, which may be the same.
	stores map[[2]int]bool
	// heldStores is stores for something that the stored value leads to.
	heldStores map[[2]int]bool
	// freshStores[j]: the function stores its own fresh allocations at place j.
	freshStores map[int]bool
	// writes has the places whose memory the function may write to.
	writes map[int]bool
	// other holds the results that may also refer to storage that is neither
	// fresh nor a parameter's: a package variable, a captured one, the result
	// of an unknown call.
	other map[int]bool

	// otherHeld holds the results that are new but lead to such storage.
	otherHeld map[int]bool
	// kept holds the results that are new and that others can reach as well,
	// keptBehind those that lead to something new of which that is true.
	kept, keptBehind map[int]bool
	// shared holds the results that lead to memory of the function to which
	// another result or an argument leads as well.
	shared map[int]bool
	// otherStores[j]: the function stores a reference to storage that others can
	// reach, or a new allocation that leads there, at place j.
	otherStores map[int]bool

	// While a recursion is summarised, open and openResults are what is still
	// assumed about it: places that may leave in a way nobody has seen, and
	// results that may be anything. A settled summary has none.
	open, openResults map[int]bool
	settled           bool
}

// summarise computes the summary of every function, callees first. Functions
// that call each other in a cycle are summarised together, by settle. It hands out
// the analysis of every function with the final summaries of its callees.
func summarise(g *flow.Graph, sums effects.Summaries, each func(*funcAnalysis)) map[*ssa.Function]*freshInfo {
	info := map[*ssa.Function]*freshInfo{}
	for _, group := range callGroups(g) {
		if fn := group[0]; len(group) == 1 && !slices.Contains(staticCallees(fn), fn) {
			fa := analysisOf(g, fn, sums, info)
			info[fn] = fa.freshResults()
			info[fn].settled = true
			each(fa)
			continue
		}
		settle(g, group, sums, info, mostChanges(group))
		for _, fn := range group {
			each(analysisOf(g, fn, sums, info))
		}
	}
	return info
}

func analysisOf(g *flow.Graph, fn *ssa.Function, sums effects.Summaries, info map[*ssa.Function]*freshInfo) *funcAnalysis {
	fa := newFuncAnalysis(g, fn, sums, info)
	fa.run()
	return fa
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
// pair of a kind and of parameters or results, or one of the few kinds of escape of
// a parameter. The text that a report shows grows with every call on the way, but
// nothing compares it.
//
// limit is the number of changes after which settle gives up and says of every
// function that it may do anything. No program gets there: it is for a mistake
// in the argument above.
func settle(g *flow.Graph, group []*ssa.Function, sums effects.Summaries, info map[*ssa.Function]*freshInfo, limit int) {
	callers := map[*ssa.Function][]*ssa.Function{}
	for _, fn := range group {
		fi := newFreshInfo()
		for i := range 2 * len(fn.Params) {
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
				next := analysisOf(g, fn, sums, info).freshResults()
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
			fi.esc[i], _ = addEscape(fi.esc[i], escape{kind: escUnknown, detail: recursion})
		}
		for i := range fi.openResults {
			fi.other[i] = true
		}
		fi.open, fi.openResults, fi.settled = nil, nil, true
	}
}

// mostChanges is how often the summaries of a group can change. For a function
// with P places, two for each parameter, and R results there are 6R + 2RP + 2P² + 3P
// facts besides the escapes and P + R assumptions. A place has one escape for each
// kind, and each may say once that there is more.
func mostChanges(group []*ssa.Function) int {
	places, results, facts := 0, 0, 0
	for _, fn := range group {
		p, r := 2*len(fn.Params), fn.Signature.Results().Len()
		places, results = places+p, results+r
		facts += 6*r + 2*r*p + 2*p*p + 3*p
	}
	return facts + 2*escapeKinds*places + places + results
}

// anything is the summary of a function that may do whatever a function can do.
func anything(fn *ssa.Function) *freshInfo {
	fi := newFreshInfo()
	fi.settled = true
	for r := range fn.Signature.Results().Len() {
		fi.fresh[r], fi.other[r], fi.otherHeld[r], fi.shared[r] = true, true, true, true
		fi.kept[r], fi.keptBehind[r] = true, true
		for p := range 2 * len(fn.Params) {
			fi.params[r] = append(fi.params[r], p)
			fi.holds[r] = append(fi.holds[r], p)
		}
	}
	for p := range 2 * len(fn.Params) {
		fi.esc[p] = []escape{{kind: escUnknown, detail: recursion}}
		fi.freshStores[p], fi.otherStores[p], fi.writes[p] = true, true, true
		for q := range 2 * len(fn.Params) {
			fi.stores[[2]int{p, q}], fi.heldStores[[2]int{p, q}] = true, true
		}
	}
	return fi
}

// join adds what was seen in b to a and reports whether that was new.
func (a *freshInfo) join(b *freshInfo) bool {
	changed := false
	for _, m := range []struct{ to, from map[int]bool }{
		{a.fresh, b.fresh}, {a.other, b.other}, {a.otherHeld, b.otherHeld}, {a.shared, b.shared}, {a.kept, b.kept}, {a.keptBehind, b.keptBehind}, {a.writes, b.writes}, {a.freshStores, b.freshStores}, {a.otherStores, b.otherStores},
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
			with, added := addEscape(a.esc[i], e)
			a.esc[i] = with
			changed = changed || added
		}
		for k, e := range a.esc[i] {
			a.esc[i][k] = e.summarised()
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
	fi.writes = fa.writes
	for j, set := range fa.into {
		for n := range set {
			if n.param > 0 {
				fi.stores[[2]int{n.param - 1, j}] = true
			}
			fi.freshStores[j] = fi.freshStores[j] || !n.external
		}
		for n := range within(set) {
			if n.external && n.param == 0 && !n.open || has(fa.public, n) {
				fi.otherStores[j] = true
			}
			if n.external {
				continue
			}
			for b := range n.borrows {
				if b.param > 0 {
					fi.heldStores[[2]int{b.param - 1, j}] = true
				}
			}
		}
	}
	for i, p := range fa.fn.Params {
		n := fa.ext[p]
		if n == nil {
			continue
		}
		for place, es := range map[int][]escape{itself(i): n.esc, behind(i): n.behind.esc} {
			for _, e := range es {
				switch {
				case e.open:
					fi.open[place] = true
				case !e.stored && e.kind != escReturned: // results and stores have fields of their own
					fi.esc[place] = append(fi.esc[place], e.summarised())
				}
			}
		}
	}
	for n := range fa.taken {
		if n.param > 0 {
			e := escape{kind: escUnknown, detail: "others get at what leads to it while the function runs"}
			p := behind((n.param - 1) / 2)
			fi.esc[p], _ = addEscape(fi.esc[p], e)
		}
	}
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
				if !n.external && (e.lets() || e.stored && !loaded) {
					fi.other[idx] = true // others can reach it as well
					fi.kept[idx] = fi.kept[idx] || e.lets()
				}
			}
			if has(fa.public, n) {
				fi.other[idx], fi.kept[idx] = true, true
			}
			if !n.external && has(fa.assumed, n) {
				fi.openResults[idx] = true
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
			fi.keptBehind[idx] = fi.keptBehind[idx] || has(fa.public, n) && !has(set, n)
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
		fresh: map[int]bool{}, other: map[int]bool{}, otherHeld: map[int]bool{}, shared: map[int]bool{}, kept: map[int]bool{}, keptBehind: map[int]bool{}, writes: map[int]bool{},
		params: map[int][]int{}, holds: map[int][]int{}, esc: map[int][]escape{},
		stores: map[[2]int]bool{}, heldStores: map[[2]int]bool{}, freshStores: map[int]bool{}, otherStores: map[int]bool{},
		open: map[int]bool{}, openResults: map[int]bool{},
	}
}

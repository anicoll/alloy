// Package check independently validates a proposed release for one
// allocation site against the proof conditions for the v1 subset.
//
// It deliberately re-derives its evidence from the SSA graph (uses,
// call sites, block structure) rather than trusting the trace that
// proposed the candidate: the trace supplies paths and blockers, the
// checker replays the conditions. A candidate requires every condition
// to hold and no blockers; anything else is unknown. Even a passing
// candidate is only a candidate in v1 — panic-path cleanup and lowered
// pointer liveness are listed as pending checks by the caller.
package check

import (
	"fmt"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
)

// Condition is one proof obligation and its outcome.
type Condition struct {
	Code   string `json:"code"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ReleasePoint is where the analysed program could reclaim storage:
// after Instr in Func, once every tracked access on that path through
// Func is complete. A function may need several (one per branch exit).
type ReleasePoint struct {
	Func        *ssa.Function
	Instr       ssa.Instruction
	Kind        string // access kind, or "exit" for a return-block release
	AccessCount int
}

// Verdict is the outcome of checking one site.
type Verdict struct {
	Conditions []Condition
	Candidate  bool
	Release    *ReleasePoint  // primary (first) release point
	Releases   []ReleasePoint // all release points (branch exits)
	Terminal   *ssa.Function
	Path       []string // provenance witness path to the terminal value
}

func cond(code string, ok bool, detail string) Condition {
	return Condition{Code: code, OK: ok, Detail: detail}
}

// Check validates a release candidate for site from trace tr.
func Check(g *flow.Graph, site *flow.AllocSite, tr *flow.Trace, sums effects.Summaries) Verdict {
	v := Verdict{}
	add := func(c Condition) { v.Conditions = append(v.Conditions, c) }

	// 1. Supported, non-loop allocation site: one abstract site must
	//    stand for one dynamic object per proof.
	supported := site.Kind == "make_slice" || site.Kind == "alloc"
	add(cond("supported_site_kind", supported,
		fmt.Sprintf("site kind %s (%s)", site.Kind, site.Object)))
	add(cond("not_in_loop", !site.InLoop,
		"allocation site is not inside a loop; a loop site may denote many live objects and needs a per-iteration proof"))
	add(cond("no_blockers", len(tr.Blockers) == 0,
		blockerSummary(tr)))

	// 2. The producing function must hand the object to exactly one
	//    result (or not at all, for a local release).
	results := map[int]bool{}
	for _, r := range tr.Returns {
		if r.Func == site.Function {
			results[r.ResultIndex] = true
		}
	}
	add(cond("single_result_transfer", len(results) <= 1,
		fmt.Sprintf("producing function returns the tracked storage as %d distinct result(s)", len(results))))

	// 3. Unique transfer: no value is spawned twice, no spawn sits in a
	//    loop, and the parent keeps no usable alias after a spawn
	//    (directly, or via closure capture).
	byValue := map[ssa.Value]int{}
	for _, s := range tr.Spawns {
		byValue[s.Value]++
	}
	multi := ""
	for val, n := range byValue {
		if n > 1 {
			multi = fmt.Sprintf("value %s is transferred to goroutines %d times", flow.DescribeValue(val), n)
		}
	}
	add(cond("unique_spawn_transfer", multi == "", multiOr(multi, "each tracked value is transferred at most once")))
	loopSpawn := ""
	for _, s := range tr.Spawns {
		if s.Instr != nil && s.Instr.Block() != nil && flow.BlockInLoop(s.Instr.Block()) {
			loopSpawn = fmt.Sprintf("spawn in %s occurs inside a loop", s.Parent.String())
		}
	}
	add(cond("spawn_not_in_loop", loopSpawn == "", multiOr(loopSpawn, "no spawn occurs inside a loop")))

	parentOK, parentDetail := parentAliasOK(g, tr)
	add(cond("no_parent_alias_after_spawn", parentOK, parentDetail))

	// 4. Deferred / exceptional uses defeat a simple release point.
	exc := ""
	for _, b := range tr.Blockers {
		if b.Code == "deferred_use" || b.Code == "panic_escape" {
			exc = fmt.Sprintf("%s: %s", b.Code, b.Detail)
			break
		}
	}
	add(cond("no_deferred_or_panic_use", exc == "", multiOr(exc, "no deferred or panic-path use of the tracked storage")))

	// 5. Terminal functions (one per transfer path from the producer)
	//    and release points after each terminal's last access.
	terminals, termDetail, termOK := terminalFuncs(g, site, tr)
	if len(terminals) > 0 {
		v.Terminal = terminals[0]
		v.Path = tr.Values[terminalValue(tr, terminals[0])]
	}
	if v.Path == nil {
		v.Path = tr.Values[site.Value] // witness fallback (e.g. fork/cycle failures)
	}
	var releases []ReleasePoint
	if termOK {
		for _, tf := range terminals {
			rels, det, ok := releasePoints(g, tf, tr)
			if !ok {
				termOK = false
				termDetail = det
				releases = nil
				break
			}
			releases = append(releases, rels...)
		}
		if termOK {
			termDetail = fmt.Sprintf("%d terminal function(s) %s; %d release point(s) cover every path", len(terminals), funcNames(terminals), len(releases))
		}
	}
	add(cond("terminal_release_point", termOK, termDetail))
	v.Releases = releases
	if len(releases) > 0 {
		v.Release = &releases[0]
	}

	// 6. Channel transfers must be scalar-only (a reference send is a
	//    blocker, but name the condition explicitly).
	sendOK := !tr.HasBlockerCode("send_reference")
	add(cond("scalar_channel_only", sendOK,
		"no reference value is sent on a channel; only scalar copies may cross"))

	v.Candidate = supported && !site.InLoop && len(tr.Blockers) == 0 && parentOK && termOK && len(releases) > 0
	for _, c := range v.Conditions {
		if !c.OK {
			v.Candidate = false
		}
	}
	return v
}

func multiOr(s, def string) string {
	if s != "" {
		return s
	}
	return def
}

func blockerSummary(tr *flow.Trace) string {
	if len(tr.Blockers) == 0 {
		return "provenance walk found no escapes or unmodelled uses"
	}
	parts := []string{}
	seen := map[string]bool{}
	for _, b := range tr.Blockers {
		if !seen[b.Code] {
			seen[b.Code] = true
			parts = append(parts, b.Code)
		}
	}
	return fmt.Sprintf("%d blocker(s): %s", len(tr.Blockers), strings.Join(parts, ", "))
}

// parentAliasOK replays the no-surviving-parent-alias condition by
// scanning SSA uses directly (not the trace's spawn list alone).
func parentAliasOK(g *flow.Graph, tr *flow.Trace) (bool, string) {
	for _, s := range tr.Spawns {
		for _, u := range g.Uses[s.Value] {
			if u.Func != s.Parent || u.Instr == s.Instr {
				continue
			}
			if _, isPhi := u.Instr.(*ssa.Phi); isPhi {
				continue // a phi is value plumbing; its result is checked as its own value
			}
			if !isAfter(u.Instr, s.Instr) {
				continue // use completes before the transfer
			}
			return false, fmt.Sprintf("parent %s keeps a usable alias of %s after spawning %s (use in %T)",
				s.Parent.String(), flow.DescribeValue(s.Value), calleeName(s.Callee), u.Instr)
		}
	}
	// Closure captures: the binding value may be used in the parent only
	// to build the closure environment.
	for _, c := range tr.Captures {
		parent := g.FuncOf(c.Instr)
		if parent == nil {
			continue
		}
		for _, u := range g.Uses[c.Binding] {
			if u.Func != parent {
				continue
			}
			if _, isClosure := u.Instr.(*ssa.MakeClosure); isClosure {
				continue
			}
			if _, isPhi := u.Instr.(*ssa.Phi); isPhi {
				continue
			}
			if !isAfter(u.Instr, c.Instr) {
				continue // assignment/use completes before capture
			}
			return false, fmt.Sprintf("parent %s keeps a usable alias of captured value %s (use in %T)",
				parent.String(), flow.DescribeValue(c.Binding), u.Instr)
		}
	}
	return true, "no surviving parent alias after any spawn/capture transfer"
}

func calleeName(fn *ssa.Function) string {
	if fn == nil {
		return "an unmodelled function"
	}
	return fn.String()
}

// terminalFuncs enumerates the transfer paths a dynamic instance can
// take from the producing function: at each function it either spawns
// the tracked storage (exactly once), captures it into a spawned
// closure, returns it to a caller (branching over every caller —
// distinct call sites are distinct dynamic instances), or stops
// (terminal). A function that both spawns and returns the storage, or
// spawns it more than once, forks ownership and fails. Every path's
// terminal must release soundly (checked by the caller).
func terminalFuncs(g *flow.Graph, site *flow.AllocSite, tr *flow.Trace) ([]*ssa.Function, string, bool) {
	var terminals []*ssa.Function
	seenTerm := map[*ssa.Function]bool{}
	steps := 0
	var dfs func(cur *ssa.Function, path map[*ssa.Function]bool) (string, bool)
	dfs = func(cur *ssa.Function, path map[*ssa.Function]bool) (string, bool) {
		steps++
		if steps > 10000 {
			return "transfer path enumeration exceeded step bound", false
		}
		if path[cur] {
			return fmt.Sprintf("transfer path cycles through %s", cur.String()), false
		}
		path[cur] = true
		defer delete(path, cur)

		var spawns []flow.Spawn
		for _, s := range tr.Spawns {
			if s.Parent == cur {
				spawns = append(spawns, s)
			}
		}
		ret := returnsTracked(tr, cur)

		if len(spawns) > 1 {
			return fmt.Sprintf("%s spawns the tracked storage %d times (fan-out defeats a unique-owner release)", cur.String(), len(spawns)), false
		}
		if len(spawns) == 1 && ret {
			return fmt.Sprintf("%s both spawns and returns the tracked storage (ownership fork)", cur.String()), false
		}
		if len(spawns) == 1 {
			if spawns[0].Callee == nil {
				return fmt.Sprintf("spawn target of %s is unmodelled", cur.String()), false
			}
			return dfs(spawns[0].Callee, path)
		}

		// Spawned closure capture transfers the obligation to the closure.
		var closureFuncs []*ssa.Function
		seen := map[*ssa.Function]bool{}
		for _, c := range tr.Captures {
			if g.FuncOf(c.Instr) == cur && c.ClosureFunc != nil && !seen[c.ClosureFunc] {
				seen[c.ClosureFunc] = true
				closureFuncs = append(closureFuncs, c.ClosureFunc)
			}
		}
		if len(closureFuncs) > 1 {
			return fmt.Sprintf("%s captures the tracked storage into %d closures", cur.String(), len(closureFuncs)), false
		}
		if len(closureFuncs) == 1 && !tr.HasBlockerCode("closure_capture_escape") {
			if ret {
				return fmt.Sprintf("%s both captures (spawned closure) and returns the tracked storage (ownership fork)", cur.String()), false
			}
			return dfs(closureFuncs[0], path)
		}

		if ret {
			var callers []*ssa.Function
			seenCaller := map[*ssa.Function]bool{}
			for _, cs := range g.CallSites[cur] {
				if cs.Kind == "call" && !seenCaller[cs.Caller] {
					seenCaller[cs.Caller] = true
					callers = append(callers, cs.Caller)
				}
			}
			if len(callers) == 0 {
				return "tracked storage is returned to an unknown caller", false
			}
			for _, caller := range callers {
				if det, ok := dfs(caller, path); !ok {
					return det, false
				}
			}
			return "", true
		}
		// Neither spawns, captures nor returns it: terminal.
		if !seenTerm[cur] {
			seenTerm[cur] = true
			terminals = append(terminals, cur)
		}
		return "", true
	}
	if det, ok := dfs(site.Function, map[*ssa.Function]bool{}); !ok {
		return terminals, det, false
	}
	if len(terminals) == 0 {
		return terminals, "no terminal function reached", false
	}
	return terminals, "", true
}

func funcNames(fns []*ssa.Function) string {
	names := make([]string, len(fns))
	for i, fn := range fns {
		names[i] = fn.String()
	}
	return strings.Join(names, ", ")
}

func returnsTracked(tr *flow.Trace, fn *ssa.Function) bool {
	for _, r := range tr.Returns {
		if r.Func == fn {
			return true
		}
	}
	return false
}

// terminalValue picks a representative tracked value defined in fn
// (its parameter/freevar/derived value) for the witness path.
func terminalValue(tr *flow.Trace, fn *ssa.Function) ssa.Value {
	// Prefer the callee parameter reached via a spawn into fn.
	for _, sp := range tr.Spawns {
		if sp.Callee == fn && sp.ArgIndex >= 0 && sp.ArgIndex < len(fn.Params) {
			return fn.Params[sp.ArgIndex]
		}
	}
	for _, c := range tr.Captures {
		if c.ClosureFunc == fn && c.FreeVarIndex >= 0 && c.FreeVarIndex < len(fn.FreeVars) {
			return fn.FreeVars[c.FreeVarIndex]
		}
	}
	for v := range tr.Values {
		if v.Parent() == fn {
			return v
		}
	}
	return nil
}

// releasePoints computes a release after the last tracked access on
// every path through the terminal function:
//
//   - a block containing accesses gets a release after its last access
//     only if no *further* tracked access is reachable from it
//     (access-terminal block); otherwise an early release could be
//     followed by a later access on some path — rejected.
//   - every return block must be covered: by a release in the block
//     itself, by a release in a dominating block, or by an exit release
//     at the return instruction.
//
// The single-block case is the common special case (one release after
// the last load, before any blocking send that follows it).
func releasePoints(g *flow.Graph, fn *ssa.Function, tr *flow.Trace) ([]ReleasePoint, string, bool) {
	if fn == nil {
		return nil, "no terminal function", false
	}
	accessesByBlock := map[*ssa.BasicBlock][]flow.Access{}
	total := 0
	for _, a := range tr.Accesses {
		if a.Func == fn && a.Instr != nil && a.Instr.Block() != nil {
			accessesByBlock[a.Instr.Block()] = append(accessesByBlock[a.Instr.Block()], a)
			total++
		}
	}
	if total == 0 {
		return nil, fmt.Sprintf("terminal function %s performs no tracked access to release after", fn.String()), false
	}
	orderInBlock := func(b *ssa.BasicBlock, ins ssa.Instruction) int {
		for i, x := range b.Instrs {
			if x == ins {
				return i
			}
		}
		return -1
	}
	reachableAccessAfter := func(b *ssa.BasicBlock) bool {
		seen := map[*ssa.BasicBlock]bool{}
		stack := append([]*ssa.BasicBlock{}, b.Succs...)
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if len(accessesByBlock[cur]) > 0 {
				return true
			}
			if seen[cur] {
				continue
			}
			seen[cur] = true
			stack = append(stack, cur.Succs...)
		}
		return false
	}
	var releases []ReleasePoint
	releaseBlocks := map[*ssa.BasicBlock]bool{}
	for _, b := range fn.Blocks {
		accs := accessesByBlock[b]
		if len(accs) == 0 {
			continue
		}
		if reachableAccessAfter(b) {
			return nil, fmt.Sprintf("tracked accesses in %s can be followed by further tracked accesses on another iteration/path; no single release point is modelled for this shape in v1", fn.String()), false
		}
		last := accs[0]
		for _, a := range accs[1:] {
			if orderInBlock(b, a.Instr) > orderInBlock(b, last.Instr) {
				last = a
			}
		}
		releases = append(releases, ReleasePoint{Func: fn, Instr: last.Instr, Kind: last.Kind, AccessCount: len(accs)})
		releaseBlocks[b] = true
	}
	// Cover every return block.
	for _, b := range fn.Blocks {
		var ret *ssa.Return
		for _, ins := range b.Instrs {
			if r, ok := ins.(*ssa.Return); ok {
				ret = r
			}
		}
		if ret == nil {
			continue
		}
		if releaseBlocks[b] {
			continue
		}
		covered := false
		for rb := range releaseBlocks {
			if dominates(rb, b) {
				covered = true
				break
			}
		}
		if !covered {
			releases = append(releases, ReleasePoint{Func: fn, Instr: ret, Kind: "exit", AccessCount: 0})
			releaseBlocks[b] = true
		}
	}
	if len(releases) == 0 {
		return nil, fmt.Sprintf("no release point covers the exits of %s", fn.String()), false
	}
	return releases, fmt.Sprintf("%d release point(s) in %s cover every exit after the last access on its path", len(releases), fn.String()), true
}

// isAfter reports whether instruction a executes after instruction b
// within the same function, under a conservative ordering: same-block
// index order; otherwise dominance (b's block dominates a's => after;
// a's dominates b's => before). Unknown orderings, and loop blocks
// (a dominating use may still execute after b in a later iteration),
// count as after. Callers compare instructions from one function.
func isAfter(a, b ssa.Instruction) bool {
	if a == nil || b == nil {
		return true
	}
	ba, bb := a.Block(), b.Block()
	if ba == nil || bb == nil {
		return true
	}
	if ba == bb {
		if flow.BlockInLoop(ba) {
			return true
		}
		ia, ib := -1, -1
		for i, ins := range ba.Instrs {
			if ins == a {
				ia = i
			}
			if ins == b {
				ib = i
			}
		}
		if ia < 0 || ib < 0 {
			return true
		}
		return ia > ib
	}
	if dominates(bb, ba) {
		return true
	}
	if dominates(ba, bb) && !flow.BlockInLoop(ba) && !flow.BlockInLoop(bb) {
		return false
	}
	return true
}

// dominates reports whether block a dominates block b.
func dominates(a, b *ssa.BasicBlock) bool {
	if a == nil || b == nil {
		return false
	}
	for cur := b; cur != nil; cur = cur.Idom() {
		if cur == a {
			return true
		}
	}
	return false
}

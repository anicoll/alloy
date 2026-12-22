// Package check validates a proposed release for one allocation site against
// the proof conditions for the v1 subset.
//
// It is not independent of the analyser. It replays the release conditions
// over the same SSA graph, and takes returns, spawns, sends, accesses and
// blockers from the trace that proposed the candidate: a fact flow misses is
// missed here too (audit VER-007, ARCH-005). A candidate requires every condition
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
	// Blockers are the trace blockers still in force after any
	// validated channel-transfer suppression.
	Blockers []flow.Blocker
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
	chanProof := channelProof(g, tr)
	effective := effectiveBlockers(tr, chanProof)
	v.Blockers = effective
	add(cond("no_blockers", len(effective) == 0,
		blockerSummary(effective)))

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
	terminals, joinWaits, termDetail, termOK := terminalFuncs(g, site, tr)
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
			rels, det, ok := releasePoints(g, tf, tr, joinWaits[tf])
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

	// 6. Reference channel transfers require a validated closed-set
	//    single-sender/single-receiver unbuffered proof (scalar sends
	//    of loaded values are always fine and never reach this).
	add(cond("channel_transfer_proof", chanProof.ok, chanProof.detail))

	v.Candidate = supported && !site.InLoop && len(effective) == 0 && parentOK && termOK && len(releases) > 0 && chanProof.ok
	for _, c := range v.Conditions {
		if !c.OK {
			v.Candidate = false
		}
	}

	// 7. One release per path. It is asked only of a plan that is otherwise a
	//    candidate and recorded only when it fails, so no other site changes.
	//    The declined plan stays in Releases; the reports read releases of
	//    candidates only.
	if v.Candidate {
		if detail, ok := releaseUnique(g, tr, terminals, releases); !ok {
			add(cond("release_not_unique_on_path", false, detail))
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

func blockerSummary(blockers []flow.Blocker) string {
	if len(blockers) == 0 {
		return "provenance walk found no escapes or unmodelled uses"
	}
	parts := []string{}
	seen := map[string]bool{}
	for _, b := range blockers {
		if !seen[b.Code] {
			seen[b.Code] = true
			parts = append(parts, b.Code)
		}
	}
	return fmt.Sprintf("%d blocker(s): %s", len(blockers), strings.Join(parts, ", "))
}

type chanProofResult struct {
	ok     bool
	detail string
}

// effectiveBlockers drops channel_reference_transfer blockers when a
// validated channel transfer proof covers them.
func effectiveBlockers(tr *flow.Trace, proof chanProofResult) []flow.Blocker {
	if !proof.ok {
		return tr.Blockers
	}
	out := make([]flow.Blocker, 0, len(tr.Blockers))
	for _, b := range tr.Blockers {
		if b.Code != "channel_reference_transfer" {
			out = append(out, b)
		}
	}
	return out
}

// channelProof validates a reference transfer over a channel: exactly
// one tracked send, a unique MakeChan root with buffer size 0
// (unbuffered), exactly one send and one receive site in the whole
// modelled program, no select participation, no sender alias usable
// after the send, and a receiver distinct from the sender.
func channelProof(g *flow.Graph, tr *flow.Trace) chanProofResult {
	if len(tr.ChannelSends) == 0 {
		return chanProofResult{ok: true, detail: "no reference value is sent on a channel"}
	}
	distinct := map[ssa.Instruction]bool{}
	for _, cs := range tr.ChannelSends {
		distinct[cs.Instr] = true
	}
	if len(distinct) != 1 {
		return chanProofResult{detail: fmt.Sprintf("%d distinct channel sends of tracked references (closed-set proof needs exactly one)", len(distinct))}
	}
	cs := tr.ChannelSends[0]
	root, ok := g.ChannelRoot(cs.Chan)
	if !ok {
		return chanProofResult{detail: "channel identity cannot be resolved to a unique allocation"}
	}
	mc, isMake := root.(*ssa.MakeChan)
	if !isMake {
		return chanProofResult{detail: "channel does not resolve to a modelled make(chan)"}
	}
	sizeConst, isConst := mc.Size.(*ssa.Const)
	if !isConst || sizeConst.Int64() != 0 {
		return chanProofResult{detail: "buffered channel transfer is not modelled in v1 (per-item obligations and abandonment need a separate proof)"}
	}
	sends := g.ChannelSends(root)
	if len(sends) != 1 || sends[0].Instr != cs.Instr {
		return chanProofResult{detail: fmt.Sprintf("channel has %d send site(s) in scope; closed-set proof needs exactly the tracked one", len(sends))}
	}
	recvs := g.ChannelRecvs(root)
	if len(recvs) != 1 {
		return chanProofResult{detail: fmt.Sprintf("channel has %d receive site(s) in scope; closed-set proof needs exactly one", len(recvs))}
	}
	// No select may touch this channel.
	for _, fn := range g.Functions {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				if _, isSel := ins.(*ssa.Select); isSel {
					for _, op := range ins.Operands(nil) {
						if op != nil && *op != nil && g.ChannelRoots(*op)[root] {
							return chanProofResult{detail: "channel participates in a select (not modelled)"}
						}
					}
				}
			}
		}
	}
	// Sender must keep no usable alias after the send.
	for _, val := range flow.SortedValues(tr.Values) {
		if val.Parent() != cs.Func {
			continue
		}
		for _, u := range g.Uses[val] {
			if u.Func != cs.Func || u.Instr == cs.Instr {
				continue
			}
			if _, isPhi := u.Instr.(*ssa.Phi); isPhi {
				continue
			}
			if isAfter(u.Instr, cs.Instr) {
				return chanProofResult{detail: fmt.Sprintf("sender %s keeps a usable alias of the sent value after the send (use in %T)", cs.Func.String(), u.Instr)}
			}
		}
	}
	if recvs[0].Func == cs.Func {
		return chanProofResult{detail: "sender and receiver are the same function (unbuffered self-send cannot progress)"}
	}
	return chanProofResult{ok: true, detail: fmt.Sprintf("single sender (%s) to single receiver (%s) on an unbuffered channel; ownership transfers at rendezvous", cs.Func.String(), recvs[0].Func.String())}
}

func isWGCall(c *ssa.CallCommon, name string) bool {
	if c == nil {
		return false
	}
	needle := "(*sync.WaitGroup)." + name
	if callee := c.StaticCallee(); callee != nil && strings.Contains(callee.String(), needle) {
		return true
	}
	if c.Value != nil && strings.Contains(c.Value.String(), needle) {
		return true
	}
	return false
}

func commonHasArg(c *ssa.CallCommon, v ssa.Value) bool {
	for _, a := range c.Args {
		if a == v {
			return true
		}
	}
	return false
}

// calleeTakesWaitGroup reports whether a function has a sync.WaitGroup
// parameter: such a spawn is a candidate join, and a failed join proof
// must fail closed rather than fall through to the plain chain rule.
func calleeTakesWaitGroup(fn *ssa.Function) bool {
	if fn == nil {
		return false
	}
	for _, p := range fn.Params {
		if p != nil && p.Type() != nil && strings.Contains(p.Type().String(), "sync.WaitGroup") {
			return true
		}
	}
	return false
}

// wgOp is one WaitGroup method call found anywhere in the modelled
// world, with its argument rendered for diagnostics.
type wgOp struct {
	Name  string // Add, Done or Wait
	Func  *ssa.Function
	Instr ssa.Instruction
	Arg   ssa.Value
}

// blocksReachableFrom returns the set of blocks reachable from start via
// CFG successors (start included).
func blocksReachableFrom(start *ssa.BasicBlock) map[*ssa.BasicBlock]bool {
	seen := map[*ssa.BasicBlock]bool{}
	if start == nil {
		return seen
	}
	stack := []*ssa.BasicBlock{start}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		stack = append(stack, cur.Succs...)
	}
	return seen
}

// instrIndex returns the position of ins within its block, or -1.
func instrIndex(b *ssa.BasicBlock, ins ssa.Instruction) int {
	for i, x := range b.Instrs {
		if x == ins {
			return i
		}
	}
	return -1
}

// trackedAccessFuncs is the set of functions performing at least one
// modelled dereference of tracked storage in this trace.
func trackedAccessFuncs(tr *flow.Trace) map[*ssa.Function]bool {
	set := map[*ssa.Function]bool{}
	for _, a := range tr.Accesses {
		if a.Func != nil {
			set[a.Func] = true
		}
	}
	return set
}

// callClosure returns fn plus every function statically reachable from
// it through modelled call sites (cycles terminate).
func callClosure(g *flow.Graph, fn *ssa.Function) map[*ssa.Function]bool {
	set := map[*ssa.Function]bool{}
	if fn == nil {
		return set
	}
	stack := []*ssa.Function{fn}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if set[cur] {
			continue
		}
		set[cur] = true
		for _, b := range cur.Blocks {
			for _, ins := range b.Instrs {
				call, isCall := ins.(*ssa.Call)
				if !isCall {
					continue
				}
				if callee := call.Common().StaticCallee(); callee != nil && !set[callee] {
					stack = append(stack, callee)
				}
			}
		}
	}
	return set
}

// joinedBorrow validates the WaitGroup joined-borrowing shape for one
// spawn. It establishes, per issue #9 §1:
//
//   - known group identity: the exact WaitGroup value passed at spawn is
//     the only one operated on in the modelled world (any other Add/Done/
//     Wait on a different or aliased value fails closed);
//   - exactly one Add of constant delta 1, before publication;
//   - exactly one Wait after publication, and no other WaitGroup traffic;
//   - every feasible completion signal (Done) occurs after every relevant
//     access: no tracked access is reachable from any Done through the
//     child's CFG or its synchronous call closure;
//   - no descendant retention: the child neither spawns onward, sends the
//     value on a channel, nor returns it.
//
// Returns the Wait instruction and a diagnostic detail naming the
// completion signal and any surviving access when the proof fails.
func joinedBorrow(g *flow.Graph, tr *flow.Trace, s flow.Spawn) (ssa.Instruction, string, bool) {
	fail := func(format string, args ...any) (ssa.Instruction, string, bool) {
		return nil, fmt.Sprintf(format, args...), false
	}
	goIns, ok := s.Instr.(*ssa.Go)
	if !ok || s.Callee == nil || s.Parent == nil {
		return fail("spawn is not a resolvable go statement")
	}
	args := goIns.Common().Args
	wgIdx := -1
	var wgVal ssa.Value
	for j, a := range args {
		if j == s.ArgIndex {
			continue
		}
		if j < len(s.Callee.Params) && strings.Contains(s.Callee.Params[j].Type().String(), "sync.WaitGroup") {
			wgIdx = j
			wgVal = a
			break
		}
	}
	if wgIdx < 0 {
		return fail("no sync.WaitGroup argument found at the spawn of %s", s.Callee.String())
	}
	wgParam := s.Callee.Params[wgIdx]

	// Known identity: the group is the exact value passed at the spawn. The
	// parent operates on it through that value (wgVal); the child operates on
	// it through its parameter (wgParam) — the same group value across the
	// call boundary.
	//
	// The scan is world-wide, not confined to the spawn's parent and callee:
	// a WaitGroup method call in any other function (an unrelated goroutine,
	// a helper, a closure) could denote the same group through a pointer
	// copy, and the checker cannot prove it is a different group without
	// interprocedural tracking. Any such operation on a value that is not
	// one of the two group SSA values defeats the identity proof (fail
	// closed), which is what makes an unrelated signalling goroutine
	// unsound rather than merely unmodelled.
	// The scan is world-wide: a WaitGroup method call in any function — an
	// unrelated goroutine, a helper, a closure — could denote the same group
	// through a pointer copy, and the checker cannot prove it is a different
	// group without interprocedural tracking. An operation on a value that is
	// not one of the two group SSA values defeats the identity proof (fail
	// closed), which is what makes an unrelated signalling goroutine unsound
	// rather than merely unmodelled.
	var adds, waits, plainDones, deferredDones []wgOp
	goCount := 0 // go statements that pass the group value
	for _, fn := range g.Functions {
		if fn == nil || len(fn.Blocks) == 0 {
			continue
		}
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				switch x := ins.(type) {
				case *ssa.Call:
					c := x.Common()
					if isWGCall(c, "Add") {
						if !commonHasArg(c, wgVal) {
							return fail("waitgroup identity is not confined: an Add on a value other than the spawned group occurs in %s", fn.String())
						}
						adds = append(adds, wgOp{Name: "Add", Func: fn, Instr: ins, Arg: wgVal})
					}
					if isWGCall(c, "Wait") {
						if !commonHasArg(c, wgVal) {
							return fail("waitgroup identity is not confined: a Wait on a value other than the spawned group occurs in %s", fn.String())
						}
						waits = append(waits, wgOp{Name: "Wait", Func: fn, Instr: ins, Arg: wgVal})
					}
					if isWGCall(c, "Done") {
						// The Done that matches the Add must be executed by
						// the spawned child, through its own parameter. A
						// Done on the parent's value, or one located in any
						// other function, is somebody else's completion
						// signal: Wait can return while the child is still
						// running (#92 CC-001, CC-002).
						if !commonHasArg(c, wgParam) && !commonHasArg(c, wgVal) {
							return fail("waitgroup identity is not confined: a Done on a value other than the joined group occurs in %s", fn.String())
						}
						if !commonHasArg(c, wgParam) || fn != s.Callee {
							return fail("completion signal (*sync.WaitGroup).Done at %s in %s is not executed by the spawned goroutine %s; Wait can return before the child's last access", g.Position(ins), fn.String(), s.Callee.String())
						}
						plainDones = append(plainDones, wgOp{Name: "Done", Func: fn, Instr: ins, Arg: wgParam})
					}
				case *ssa.Defer:
					c := x.Common()
					if isWGCall(c, "Done") {
						if !commonHasArg(c, wgParam) && !commonHasArg(c, wgVal) {
							return fail("waitgroup identity is not confined: a deferred Done on a value other than the joined group occurs in %s", fn.String())
						}
						if !commonHasArg(c, wgParam) || fn != s.Callee {
							return fail("deferred completion signal (*sync.WaitGroup).Done at %s in %s is not executed by the spawned goroutine %s", g.Position(ins), fn.String(), s.Callee.String())
						}
						deferredDones = append(deferredDones, wgOp{Name: "Done", Func: fn, Instr: ins, Arg: wgParam})
					}
				case *ssa.Go:
					c := x.Common()
					if isWGCall(c, "Add") || isWGCall(c, "Wait") || isWGCall(c, "Done") {
						return fail("a WaitGroup method is launched as a goroutine in %s; its execution time is not modelled", fn.String())
					}
					if commonHasArg(c, wgVal) {
						goCount++
					}
				}
			}
		}
	}
	if len(adds) == 0 && len(waits) == 0 && len(plainDones) == 0 && len(deferredDones) == 0 {
		return fail("no WaitGroup operations on the spawned group value %s", flow.DescribeValue(wgVal))
	}

	// Exactly one Add of constant delta 1 before publication. Variable or
	// zero deltas, and reuse across generations (a second Add), are not
	// modelled: matching a group to a generation needs per-generation
	// evidence v1 does not track.
	if len(adds) != 1 {
		return fail("expected exactly one (*sync.WaitGroup).Add on %s in the modelled world, found %d (reuse across generations or unresolvable deltas are not modelled)", flow.DescribeValue(wgVal), len(adds))
	}
	// The group covers exactly one goroutine: one Add(1) is matched by one
	// Done, so a second goroutine sharing the group (or the same go
	// statement executed repeatedly) lets one child's completion stand in
	// for another's.
	if goCount != 1 {
		return fail("the group %s is passed to %d go statements; one Add(1) covers exactly one goroutine", flow.DescribeValue(wgVal), goCount)
	}
	if flow.BlockInLoop(s.Instr.Block()) {
		return fail("the spawn of %s is inside a loop; one Add(1) cannot cover repeated goroutines", s.Callee.String())
	}
	addOp := adds[0]
	if flow.BlockInLoop(addOp.Instr.Block()) {
		return fail("the Add on %s is inside a loop", flow.DescribeValue(wgVal))
	}
	if addOp.Func != s.Parent {
		return fail("the single Add on %s is in %s, not the spawning parent %s", flow.DescribeValue(wgVal), addOp.Func.String(), s.Parent.String())
	}
	if isAfter(addOp.Instr, s.Instr) {
		return fail("Add on %s does not provably precede the spawn in %s", flow.DescribeValue(wgVal), s.Parent.String())
	}
	addCall := addOp.Instr.(*ssa.Call).Common()
	var deltaOK bool
	for _, a := range addCall.Args {
		if c, isConst := a.(*ssa.Const); isConst && c.Int64() == 1 {
			deltaOK = true
		}
	}
	if !deltaOK {
		return fail("Add on %s does not have a constant delta of 1 (Add(0) and variable deltas are not modelled)", flow.DescribeValue(wgVal))
	}

	// Exactly one Wait after publication, in the parent.
	if len(waits) != 1 {
		return fail("expected exactly one (*sync.WaitGroup).Wait on %s, found %d", flow.DescribeValue(wgVal), len(waits))
	}
	waitOp := waits[0]
	if waitOp.Func != s.Parent || !isAfter(waitOp.Instr, s.Instr) {
		return fail("the single Wait on %s is not provably after the spawn in %s", flow.DescribeValue(wgVal), s.Parent.String())
	}

	// Child must not retain the value beyond the join: no onward spawn,
	// no channel send, no return.
	for _, sp := range tr.Spawns {
		if sp.Parent == s.Callee {
			return fail("child %s spawns a goroutine; an unjoined descendant may outlive the WaitGroup join", s.Callee.String())
		}
	}
	for _, cs := range tr.ChannelSends {
		if cs.Func == s.Callee {
			return fail("child %s sends on a channel; ownership may escape the join", s.Callee.String())
		}
	}
	if returnsTracked(tr, s.Callee) {
		return fail("child %s returns tracked storage; ownership escapes the join", s.Callee.String())
	}

	// Completion signals: every Done must occur after every relevant
	// access. A single clean-looking Done is not enough when another path
	// signals earlier (issue #9 §1 counterexample): each Done's reachable
	// aftermath — through the child's CFG and its synchronous call closure
	// — must be free of tracked accesses.
	if len(plainDones) == 0 && len(deferredDones) == 0 {
		return fail("child %s never signals Done on %s", s.Callee.String(), flow.DescribeValue(wgVal))
	}
	if len(plainDones) > 0 && len(deferredDones) > 0 {
		return fail("child %s mixes plain and deferred Done on %s; their relative order is not modelled", s.Callee.String(), flow.DescribeValue(wgVal))
	}

	// The defer stack is not modelled in v1: a deferred call other than the
	// completion signal itself runs at return, either after a plain Done or
	// interleaved with a deferred Done in an order we cannot resolve
	// statically. Any other deferred call defeats the proof (fail closed).
	for _, b := range s.Callee.Blocks {
		for _, ins := range b.Instrs {
			d, isDefer := ins.(*ssa.Defer)
			if !isDefer {
				continue
			}
			if isWGCall(d.Common(), "Done") && commonHasArg(d.Common(), wgParam) {
				continue // the completion signal itself
			}
			return fail("child %s defers a call other than the completion signal; the defer-stack order is not modelled", s.Callee.String())
		}
	}

	accessFuncs := trackedAccessFuncs(tr)
	if len(plainDones) > 0 {
		for _, d := range plainDones {
			detail, bad := doneAfterAllAccesses(g, tr, s.Callee, d.Instr, accessFuncs)
			if bad {
				return fail("completion signal (*sync.WaitGroup).Done at %s in %s can be followed by a tracked access: %s", g.Position(d.Instr), d.Func.String(), detail)
			}
		}
	}
	// The child must signal exactly once on every path to every return,
	// and must not be able to end without returning through those paths.
	isDone := func(ins ssa.Instruction) bool {
		switch x := ins.(type) {
		case *ssa.Call:
			return isWGCall(x.Common(), "Done") && commonHasArg(x.Common(), wgParam)
		case *ssa.Defer:
			return isWGCall(x.Common(), "Done") && commonHasArg(x.Common(), wgParam)
		}
		return false
	}
	if detail, ok := signalsExactlyOnce(s.Callee, isDone); !ok {
		return fail("child %s does not signal exactly once on every exit path: %s", s.Callee.String(), detail)
	}
	if detail, ok := exitsOnlyByReturn(g, s.Callee); !ok {
		return fail("child %s: %s", s.Callee.String(), detail)
	}

	// A deferred Done runs at return, after every access in the body and
	// every synchronous callee: no ordering check is needed beyond the
	// defer-stack rule above.

	return waitOp.Instr, fmt.Sprintf("joined borrow on %s: Add(1) before spawn, Done after all child accesses, Wait joins; release may follow the parent's post-Wait access", flow.DescribeValue(wgVal)), true
}

// signalsExactlyOnce reports whether every path from fn's entry to every
// return executes exactly one instruction satisfying isDone. It is a
// forward dataflow over {0, 1, 2+} executions per block, so loops and
// branches are handled without enumerating paths. A path that returns with
// zero signals leaves Wait blocked or satisfied by another goroutine; a
// path with two drives the counter negative.
func signalsExactlyOnce(fn *ssa.Function, isDone func(ssa.Instruction) bool) (string, bool) {
	if len(fn.Blocks) == 0 {
		return "child has no body", false
	}
	const (
		c0 = 1 << iota
		c1
		c2
	)
	in := map[*ssa.BasicBlock]uint8{fn.Blocks[0]: c0}
	work := []*ssa.BasicBlock{fn.Blocks[0]}
	step := func(set uint8, b *ssa.BasicBlock) uint8 {
		for _, ins := range b.Instrs {
			if !isDone(ins) {
				continue
			}
			var next uint8
			if set&c0 != 0 {
				next |= c1
			}
			if set&(c1|c2) != 0 {
				next |= c2
			}
			set = next
		}
		return set
	}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		out := step(in[b], b)
		for _, sc := range b.Succs {
			if merged := in[sc] | out; merged != in[sc] {
				in[sc] = merged
				work = append(work, sc)
			}
		}
	}
	for _, b := range fn.Blocks {
		if len(b.Instrs) == 0 {
			continue
		}
		if _, isRet := b.Instrs[len(b.Instrs)-1].(*ssa.Return); !isRet {
			continue
		}
		if _, reached := in[b]; !reached {
			continue
		}
		if out := step(in[b], b); out != c1 {
			switch {
			case out&c0 != 0:
				return fmt.Sprintf("a path to the return in block %d executes no completion signal", b.Index), false
			default:
				return fmt.Sprintf("a path to the return in block %d executes more than one completion signal", b.Index), false
			}
		}
	}
	return "", true
}

// exitsOnlyByReturn rejects a child that can end its goroutine without
// returning through the paths signalsExactlyOnce checked: runtime.Goexit
// anywhere in its synchronous call closure, or a recursive call that would
// signal once per activation.
func exitsOnlyByReturn(g *flow.Graph, fn *ssa.Function) (string, bool) {
	for f := range callClosure(g, fn) {
		for _, b := range f.Blocks {
			for _, ins := range b.Instrs {
				call, ok := ins.(*ssa.Call)
				if !ok {
					continue
				}
				callee := call.Common().StaticCallee()
				if callee == nil {
					continue
				}
				if callee.Pkg != nil && callee.Pkg.Pkg.Path() == "runtime" && callee.Name() == "Goexit" {
					return "calls runtime.Goexit, which ends the goroutine without a completion signal", false
				}
				if f == fn && callClosure(g, callee)[fn] {
					return "is recursive; the completion signal would run once per activation", false
				}
			}
		}
	}
	return "", true
}

// doneAfterAllAccesses reports whether any tracked access can execute
// after instruction d in function fn: through fn's own CFG (successor
// blocks, or later instructions in d's block) and through every function
// synchronously called from those blocks. It returns a diagnostic naming
// the first offending access.
func doneAfterAllAccesses(g *flow.Graph, tr *flow.Trace, fn *ssa.Function, d ssa.Instruction, accessFuncs map[*ssa.Function]bool) (string, bool) {
	dBlock := d.Block()
	if dBlock == nil {
		return "Done instruction has no block", true
	}
	reach := blocksReachableFrom(dBlock)
	dIdx := instrIndex(dBlock, d)

	// 1. Accesses in fn itself: same block after d, or any reachable block.
	for _, a := range tr.Accesses {
		if a.Func != fn || a.Instr == nil || a.Instr.Block() == nil {
			continue
		}
		ab := a.Instr.Block()
		if ab == dBlock {
			if instrIndex(ab, a.Instr) > dIdx {
				return fmt.Sprintf("%s at %s in the same block after Done", a.Kind, g.Position(a.Instr)), true
			}
			continue
		}
		if reach[ab] {
			return fmt.Sprintf("%s at %s reachable from Done through %s's CFG", a.Kind, g.Position(a.Instr), fn.String()), true
		}
	}

	// 2. Calls made from the aftermath: pull in each callee's closure and
	//    check for tracked accesses anywhere inside it. A call after Done
	//    may read the storage synchronously before returning.
	for _, b := range fn.Blocks {
		if !reach[b] {
			continue
		}
		for _, ins := range b.Instrs {
			call, isCall := ins.(*ssa.Call)
			if !isCall || call.Common().Value == nil {
				continue
			}
			callee := call.Common().StaticCallee()
			if callee == nil {
				continue // dynamic/unmodelled: no body to inspect; blockers cover escapes
			}
			for f := range callClosure(g, callee) {
				if accessFuncs[f] {
					return fmt.Sprintf("call at %s in %s reaches %s, which performs a tracked access", g.Position(ins), fn.String(), f.String()), true
				}
			}
		}
	}
	return "", false
}

// parentAliasOK replays the no-surviving-parent-alias condition by
// scanning SSA uses directly (not the trace's spawn list alone).
//
// It is deliberately generalised over *every* tracked value in the
// transferring parent, not just the transferred value: a parent that
// spawns a closure capturing a subslice but then reads the base
// slice (or loads through an IndexAddr created before the spawn)
// still holds a usable alias of the same backing store.
func parentAliasOK(g *flow.Graph, tr *flow.Trace) (bool, string) {
	type transfer struct {
		fn     *ssa.Function
		instr  ssa.Instruction
		wait   ssa.Instruction
		joined bool
	}
	var transfers []transfer
	seen := map[ssa.Instruction]bool{}
	add := func(t transfer) {
		if t.instr == nil || seen[t.instr] {
			return
		}
		seen[t.instr] = true
		transfers = append(transfers, t)
	}
	for _, s := range tr.Spawns {
		wait, _, joined := joinedBorrow(g, tr, s)
		add(transfer{fn: s.Parent, instr: s.Instr, wait: wait, joined: joined})
	}
	for _, c := range tr.Captures {
		parent := g.FuncOf(c.Instr)
		if parent == nil {
			continue
		}
		instr := ssa.Instruction(c.Instr)
		for _, u := range g.Uses[c.Closure] {
			if _, isGo := u.Instr.(*ssa.Go); isGo {
				instr = u.Instr // transfer completes at the go statement
				break
			}
		}
		add(transfer{fn: parent, instr: instr})
	}
	for _, t := range transfers {
		for _, val := range flow.SortedValues(tr.Values) {
			if val.Parent() != t.fn {
				continue
			}
			for _, u := range g.Uses[val] {
				if u.Func != t.fn || u.Instr == t.instr {
					continue
				}
				if _, isPhi := u.Instr.(*ssa.Phi); isPhi {
					continue // value plumbing; the phi result is scanned as its own value
				}
				if !isAfter(u.Instr, t.instr) {
					continue // use completes before the transfer
				}
				if t.joined && isAfter(u.Instr, t.wait) {
					continue // use after a validated WaitGroup join
				}
				return false, fmt.Sprintf("parent %s keeps a usable alias of %s after transfer in %s (use in %T)",
					t.fn.String(), flow.DescribeValue(val), t.fn.String(), u.Instr)
			}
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
func terminalFuncs(g *flow.Graph, site *flow.AllocSite, tr *flow.Trace) ([]*ssa.Function, map[*ssa.Function]ssa.Instruction, string, bool) {
	var terminals []*ssa.Function
	joinWaits := map[*ssa.Function]ssa.Instruction{}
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

		// Distinct channel sends and spawned-closure captures from cur.
		var csends []flow.ChannelSend
		{
			seenInstr := map[ssa.Instruction]bool{}
			for _, cs := range tr.ChannelSends {
				if cs.Func == cur && !seenInstr[cs.Instr] {
					seenInstr[cs.Instr] = true
					csends = append(csends, cs)
				}
			}
		}
		var closureFuncs []*ssa.Function
		{
			seen := map[*ssa.Function]bool{}
			for _, c := range tr.Captures {
				if g.FuncOf(c.Instr) == cur && c.ClosureFunc != nil && !seen[c.ClosureFunc] {
					seen[c.ClosureFunc] = true
					closureFuncs = append(closureFuncs, c.ClosureFunc)
				}
			}
		}

		if len(spawns) > 1 {
			return fmt.Sprintf("%s spawns the tracked storage %d times (fan-out defeats a unique-owner release)", cur.String(), len(spawns)), false
		}
		if len(csends) > 1 {
			return fmt.Sprintf("%s sends the tracked storage on a channel %d times (needs a single-transfer proof)", cur.String(), len(csends)), false
		}
		if len(spawns) == 1 && ret {
			return fmt.Sprintf("%s both spawns and returns the tracked storage (ownership fork)", cur.String()), false
		}
		if len(csends) == 1 && ret {
			return fmt.Sprintf("%s both sends and returns the tracked storage (ownership fork)", cur.String()), false
		}
		if (len(spawns) == 1 && len(csends) == 1) || (len(spawns) == 1 && len(closureFuncs) == 1) || (len(csends) == 1 && len(closureFuncs) == 1) {
			return fmt.Sprintf("%s transfers the tracked storage by more than one mechanism (ownership fork)", cur.String()), false
		}
		if len(spawns) == 1 {
			if spawns[0].Callee == nil {
				return fmt.Sprintf("spawn target of %s is unmodelled", cur.String()), false
			}
			waitInstr, joinDetail, joined := joinedBorrow(g, tr, spawns[0])
			if joined {
				// Joined borrowing: the parent is the terminal owner,
				// releasing after Wait (and any post-Wait access).
				joinWaits[cur] = waitInstr
				if !seenTerm[cur] {
					seenTerm[cur] = true
					terminals = append(terminals, cur)
				}
				return "", true
			}
			if calleeTakesWaitGroup(spawns[0].Callee) {
				// The callee takes a WaitGroup but the join proof failed:
				// some path can signal completion before an access, so
				// Wait may return early and the storage may be reclaimed
				// while the child still uses it. Fail closed.
				return fmt.Sprintf("waitgroup join proof failed for spawn in %s: %s", cur.String(), joinDetail), false
			}
			// No WaitGroup at the spawn: a plain chain transfer into the
			// callee, which owns the storage from here on.
			return dfs(spawns[0].Callee, path)
		}
		if len(csends) == 1 {
			root, ok := g.ChannelRoot(csends[0].Chan)
			if !ok {
				return fmt.Sprintf("channel identity for send in %s cannot be resolved", cur.String()), false
			}
			recvs := g.ChannelRecvs(root)
			if len(recvs) == 0 {
				return fmt.Sprintf("no modelled receiver for channel sent in %s", cur.String()), false
			}
			seenRecv := map[*ssa.Function]bool{}
			for _, rv := range recvs {
				if seenRecv[rv.Func] {
					continue
				}
				seenRecv[rv.Func] = true
				if det, ok2 := dfs(rv.Func, path); !ok2 {
					return det, false
				}
			}
			return "", true
		}

		// Spawned closure capture transfers the obligation to the closure.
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
		return terminals, joinWaits, det, false
	}
	if len(terminals) == 0 {
		return terminals, joinWaits, "no terminal function reached", false
	}
	return terminals, joinWaits, "", true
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
	for _, v := range flow.SortedValues(tr.Values) {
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
func releasePoints(g *flow.Graph, fn *ssa.Function, tr *flow.Trace, waitInstr ssa.Instruction) ([]ReleasePoint, string, bool) {
	if fn == nil {
		return nil, "no terminal function", false
	}
	if waitInstr != nil {
		// Joined borrowing: this parent terminal releases only after
		// Wait returns (child Done precedes it). Single-block parents
		// only in v1: release after the last access if the parent reads
		// after Wait, else at the Wait instruction itself.
		if len(fn.Blocks) != 1 {
			return nil, fmt.Sprintf("joined-borrowing terminal %s is multi-block; join release points are not modelled in v1", fn.String()), false
		}
		blk := fn.Blocks[0]
		waitIdx := -1
		for i, ins := range blk.Instrs {
			if ins == waitInstr {
				waitIdx = i
			}
		}
		if waitIdx < 0 {
			return nil, fmt.Sprintf("join Wait instruction not found in %s", fn.String()), false
		}
		hasAfter := false
		for _, a := range tr.Accesses {
			if a.Func != fn || a.Instr == nil || a.Instr.Block() != blk {
				continue
			}
			for i, ins := range blk.Instrs {
				if ins == a.Instr && i > waitIdx {
					hasAfter = true
				}
			}
		}
		if !hasAfter {
			return []ReleasePoint{{Func: fn, Instr: waitInstr, Kind: "wait_join"}},
				fmt.Sprintf("release at WaitGroup Wait in %s (child accesses complete before Done)", fn.String()), true
		}
		// fall through: the normal last-access release is after Wait
		// because it is the maximum instruction index in the block.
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

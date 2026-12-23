package check

import (
	"fmt"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
)

// releaseUnique reports whether every path that returns passes exactly one of
// the plan's releases for one object (F120-4). It walks each terminal function
// forward, and it requires that one object meets one activation of one
// terminal function. What it cannot count it declines.
func releaseUnique(g *flow.Graph, tr *flow.Trace, terminals []*ssa.Function, releases []ReleasePoint) (string, bool) {
	o := &owners{g: g, tr: tr, state: map[*ssa.Function]ownerState{}}
	for _, fn := range terminals {
		if detail, ok := onePerReturn(fn, releases); !ok {
			return detail, false
		}
		if detail, ok := o.once(fn); !ok {
			return detail, false
		}
	}
	return "", true
}

// span is the fewest and the most releases passed on the paths to one point.
// The count stops at 2, which bounds the walk.
type span struct{ min, max int }

// onePerReturn walks fn forward from its entry. A block adds the releases it
// holds; a join keeps the smaller minimum and the larger maximum. The range
// must be exactly 1 at every return. A path that ends in a panic or never
// leaves a loop may pass none, but not two. A call that ends the process, such
// as os.Exit, is an ordinary call here: the walk goes on behind it.
func onePerReturn(fn *ssa.Function, releases []ReleasePoint) (string, bool) {
	held := map[*ssa.BasicBlock]int{}
	for _, r := range releases {
		if r.Func == fn {
			held[r.Instr.Block()]++
		}
	}
	if fn.Recover != nil && mayRecover(fn) {
		return fmt.Sprintf("a deferred call in %s may recover a panic raised before or after a release; the releases on that path cannot be counted", fn.String()), false
	}
	after := func(in span, b *ssa.BasicBlock) span {
		return span{min(in.min+held[b], 2), min(in.max+held[b], 2)}
	}
	in := map[*ssa.BasicBlock]span{fn.Blocks[0]: {}}
	work := []*ssa.BasicBlock{fn.Blocks[0]}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		out := after(in[b], b)
		for _, s := range b.Succs {
			merged := out
			if old, reached := in[s]; reached {
				merged = span{min(old.min, out.min), max(old.max, out.max)}
				if merged == old {
					continue
				}
			}
			in[s] = merged
			work = append(work, s)
		}
	}
	for _, b := range fn.Blocks {
		at, reached := in[b]
		if !reached || len(b.Instrs) == 0 {
			continue
		}
		out := after(at, b)
		_, returns := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
		switch {
		case out.max > 1:
			return fmt.Sprintf("a path through block %d of %s passes two or more releases", b.Index, fn.String()), false
		case returns && out.min < 1:
			return fmt.Sprintf("a path to the return in block %d of %s passes no release", b.Index, fn.String()), false
		}
	}
	return "", true
}

// neverRecover lists the deferred library calls whose bodies are not loaded
// and which are known not to call recover.
var neverRecover = map[string]bool{
	"(*sync.Mutex).Unlock":    true,
	"(*sync.RWMutex).Unlock":  true,
	"(*sync.RWMutex).RUnlock": true,
	"(*sync.WaitGroup).Done":  true,
}

// mayRecover reports whether a call deferred in fn can recover a panic, after
// which fn returns through its recover block. recover works only in the
// deferred function itself, so its callees do not matter. The body of a
// range-over-func loop defers into fn from a nested function.
func mayRecover(fn *ssa.Function) bool {
	found := false
	eachDefer(fn, func(d *ssa.Defer) {
		if b, ok := d.Call.Value.(*ssa.Builtin); ok {
			found = found || b.Name() == "recover"
			return
		}
		callee := d.Call.StaticCallee()
		switch {
		case callee == nil:
			found = true
		case neverRecover[callee.String()]:
		case len(callee.Blocks) == 0 || callee.Synthetic != "" && callee.Origin() == nil:
			found = true
		default:
			found = found || callsRecover(callee)
		}
	})
	return found
}

func eachDefer(fn *ssa.Function, visit func(*ssa.Defer)) {
	var walk func(f *ssa.Function)
	walk = func(f *ssa.Function) {
		for _, b := range f.Blocks {
			for _, ins := range b.Instrs {
				if d, ok := ins.(*ssa.Defer); ok && (f == fn || d.DeferStack != nil) {
					visit(d)
				}
			}
		}
		for _, a := range f.AnonFuncs {
			walk(a)
		}
	}
	walk(fn)
}

func callsRecover(fn *ssa.Function) bool {
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			if c, ok := ins.(ssa.CallInstruction); ok {
				if b, ok := c.Common().Value.(*ssa.Builtin); ok && b.Name() == "recover" {
					return true
				}
			}
		}
	}
	return false
}

type ownerState int

const (
	ownerOpen ownerState = iota + 1 // on the current chain
	ownerOnce
)

// owners decides whether one object can meet more than one activation of an
// owning function. A release point is static, so each activation of its
// function passes it again.
type owners struct {
	g     *flow.Graph
	tr    *flow.Trace
	state map[*ssa.Function]ownerState
}

// once follows the ways the object gets into fn back to its allocation. Every
// function is entered in state once, so the walk is linear in the call sites.
func (o *owners) once(fn *ssa.Function) (string, bool) {
	switch o.state[fn] {
	case ownerOnce:
		return "", true
	case ownerOpen:
		return fmt.Sprintf("the tracked storage can reach another activation of %s; the releases of one object cannot be counted", fn.String()), false
	}
	o.state[fn] = ownerOpen

	// Through a parameter or a captured variable: only by go statements, and
	// at most one in each starting function. After an ordinary call the caller
	// still owns the object, and releases it too. Several starters are fine:
	// terminalFuncs has checked that an owner hands the object on in one way,
	// so one object is with one of them.
	if o.takesTracked(fn) {
		starts := map[*ssa.Function]int{}
		for _, cs := range o.g.CallSites[fn] {
			if !o.passes(cs, fn) {
				continue
			}
			starts[cs.Caller]++
			switch {
			case cs.Kind != "go":
				return fmt.Sprintf("%s passes the tracked storage to %s by an ordinary call; both release it", cs.Caller.String(), fn.String()), false
			case starts[cs.Caller] > 1:
				return fmt.Sprintf("%s starts %s with the tracked storage more than once; each activation releases it", cs.Caller.String(), fn.String()), false
			case flow.BlockInLoop(cs.Instr.Block()):
				return fmt.Sprintf("%s starts %s with the tracked storage in a loop; each activation releases it", cs.Caller.String(), fn.String()), false
			}
			if detail, ok := o.once(cs.Caller); !ok {
				return detail, false
			}
		}
	}

	// As a call result. A call that is given the storage hands back what fn
	// already has.
	for _, r := range o.tr.Returns {
		for _, cs := range o.g.CallSites[r.Func] {
			if cs.Caller != fn || cs.Kind != "call" || o.passes(cs, r.Func) {
				continue
			}
			if detail, ok := o.once(r.Func); !ok {
				return detail, false
			}
		}
	}

	// From a channel: one send must hand over one object.
	for _, send := range o.tr.ChannelSends {
		root, ok := o.g.ChannelRoot(send.Chan)
		if !ok {
			return fmt.Sprintf("the channel that %s sends the tracked storage on is not resolved", send.Func.String()), false
		}
		for _, recv := range o.g.ChannelRecvs(root) {
			if recv.Func != fn {
				continue
			}
			if flow.BlockInLoop(send.Instr.Block()) {
				return fmt.Sprintf("%s sends the tracked storage in a loop; each receiver passes its releases", send.Func.String()), false
			}
			if detail, ok := o.once(send.Func); !ok {
				return detail, false
			}
		}
	}
	o.state[fn] = ownerOnce
	return "", true
}

// takesTracked reports whether the tracked storage enters fn from outside
// through a parameter or a captured variable.
func (o *owners) takesTracked(fn *ssa.Function) bool {
	for _, p := range fn.Params {
		if _, ok := o.tr.Values[p]; ok {
			return true
		}
	}
	return o.capturesTracked(fn)
}

func (o *owners) capturesTracked(fn *ssa.Function) bool {
	for _, v := range fn.FreeVars {
		if _, ok := o.tr.Values[v]; ok {
			return true
		}
	}
	return false
}

// passes reports whether the call site hands the tracked storage to fn.
func (o *owners) passes(cs flow.CallSiteRef, fn *ssa.Function) bool {
	if o.capturesTracked(fn) {
		return true
	}
	for i, a := range cs.Common.Args {
		if _, ok := o.tr.Values[a]; !ok || i >= len(fn.Params) {
			continue
		}
		if _, ok := o.tr.Values[fn.Params[i]]; ok {
			return true
		}
	}
	return false
}

package flow

import (
	"go/token"

	"golang.org/x/tools/go/ssa"
)

// ChannelRoots resolves a channel value back to the root value(s) it
// derives from, following changetype, phis, parameters (through every
// modelled call site), tuple extracts and closure free variables.
// Unresolvable sources (globals, call results, uncalled parameters)
// are their own roots. A unique *ssa.MakeChan root identifies one
// concrete channel buffer; anything else is opaque to the checker.
func (g *Graph) ChannelRoots(v ssa.Value) map[ssa.Value]bool {
	out := map[ssa.Value]bool{}
	g.channelAncestors(v, map[ssa.Value]bool{}, out)
	return out
}

func (g *Graph) channelAncestors(v ssa.Value, seen map[ssa.Value]bool, out map[ssa.Value]bool) {
	if v == nil || seen[v] {
		return
	}
	seen[v] = true
	switch val := v.(type) {
	case *ssa.MakeChan:
		out[v] = true
	case *ssa.ChangeType:
		g.channelAncestors(val.X, seen, out)
	case *ssa.Phi:
		for _, e := range val.Edges {
			g.channelAncestors(e, seen, out)
		}
	case *ssa.Extract:
		g.channelAncestors(val.Tuple, seen, out)
	case *ssa.Parameter:
		fn := val.Parent()
		idx := -1
		if fn != nil {
			for i, p := range fn.Params {
				if p == val {
					idx = i
				}
			}
		}
		found := false
		if fn != nil && idx >= 0 {
			for _, cs := range g.CallSites[fn] {
				if idx < len(cs.Common.Args) {
					found = true
					g.channelAncestors(cs.Common.Args[idx], seen, out)
				}
			}
		}
		if !found || g.moreCallers(fn, func(cs CallSiteRef) bool { return idx < len(cs.Common.Args) }) {
			out[v] = true
		}
	case *ssa.FreeVar:
		fn := val.Parent()
		idx := -1
		if fn != nil {
			for i, fv := range fn.FreeVars {
				if fv == val {
					idx = i
				}
			}
		}
		found := false
		if fn != nil && idx >= 0 {
			for _, f := range g.Functions {
				for _, b := range f.Blocks {
					for _, ins := range b.Instrs {
						if mc, ok := ins.(*ssa.MakeClosure); ok && mc.Fn == fn && idx < len(mc.Bindings) {
							found = true
							g.channelAncestors(mc.Bindings[idx], seen, out)
						}
					}
				}
			}
		}
		if !found {
			out[v] = true
		}
	default:
		out[v] = true
	}
}

// ChannelRoot returns the unique root of v, if there is exactly one.
func (g *Graph) ChannelRoot(v ssa.Value) (ssa.Value, bool) {
	roots := g.ChannelRoots(v)
	if len(roots) != 1 {
		return nil, false
	}
	for r := range roots {
		return r, true
	}
	return nil, false
}

// ChannelSendInfo is one send instruction on a resolved channel.
type ChannelSendInfo struct {
	Instr ssa.Instruction
	Func  *ssa.Function
	Send  *ssa.Send
}

// ChannelRecvInfo is one receive instruction on a resolved channel.
type ChannelRecvInfo struct {
	Instr ssa.Instruction
	Func  *ssa.Function
	Value ssa.Value // the UnOp receive result
}

// ChannelSends lists every send in scope on the channel rooted at root.
func (g *Graph) ChannelSends(root ssa.Value) []ChannelSendInfo {
	var out []ChannelSendInfo
	for _, fn := range g.Functions {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				if s, ok := ins.(*ssa.Send); ok && g.ChannelRoots(s.Chan)[root] {
					out = append(out, ChannelSendInfo{Instr: ins, Func: fn, Send: s})
				}
			}
		}
	}
	return out
}

// ChannelRecvs lists every receive in scope on the channel rooted at root.
func (g *Graph) ChannelRecvs(root ssa.Value) []ChannelRecvInfo {
	var out []ChannelRecvInfo
	for _, fn := range g.Functions {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				if u, ok := ins.(*ssa.UnOp); ok && u.Op == token.ARROW && g.ChannelRoots(u.X)[root] {
					out = append(out, ChannelRecvInfo{Instr: ins, Func: fn, Value: u})
				}
			}
		}
	}
	return out
}

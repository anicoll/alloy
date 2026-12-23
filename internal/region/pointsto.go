package region

import (
	"cmp"
	"fmt"
	"go/token"
	gotypes "go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/summary"
)

// Escape kinds recorded on a node.
const (
	escReturned   = AliasReturned
	escGlobal     = AliasGlobal
	escParamMem   = AliasParameter
	escClosure    = AliasClosure
	escChannel    = AliasChannel
	escGoroutine  = AliasGoroutine
	escUnknown    = AliasUnknownCall
	escRetains    = AliasCalleeRetains
	escMap        = AliasMap
	escPanic      = AliasPanic
	escBoxedStore = AliasBoxed
)

type escape struct {
	kind   string
	pos    string
	detail string
	// open marks an escape assumed for a recursion (summarise), not one seen.
	open bool
	// stored marks a store into a parameter's memory. The summary has those as
	// stores and heldStores.
	stored bool
}

type nset map[*node]struct{}

func (s nset) add(n *node) bool {
	if _, ok := s[n]; ok {
		return false
	}
	s[n] = struct{}{}
	return true
}

func (s nset) addAll(o nset) bool {
	changed := false
	for n := range o {
		if s.add(n) {
			changed = true
		}
	}
	return changed
}

// node is an abstract storage location: an allocation site, the fresh
// result of an in-scope producer call, or a class of external storage.
type node struct {
	id       int
	kind     string // alloc, make_slice, make_map, make_chan, call_result, external
	label    string
	site     *flow.AllocSite
	producer *ssa.Function
	child    *node
	// param is 1 + the parameter index for a parameter's storage.
	param int
	// typ is the static type of values that point at the node.
	typ      gotypes.Type
	block    *ssa.BasicBlock
	external bool
	// open marks the assumed result of a recursion (summarise).
	open bool
	// cell marks a variable cell: a pointer-typed local whose address is
	// taken. A cell carries values; it does not own them.
	cell bool
	// holder marks what a call returns when that is not an argument but leads
	// to one, through any number of addresses. Nothing is known about the
	// layout, so a load yields the holder again besides what it holds.
	holder bool

	contents nset
	esc      []escape
	escSeen  map[string]bool
	// borrows records external storage stored into this node.
	borrows map[*node]string
	// uses are the instructions that touch a value pointing at the node.
	lastUse token.Pos
}

// edge provenance for cycle classification.
type edgeInfo struct {
	dynamic bool
	// replaced: a loop stores fresh in-loop allocations into a holder that
	// outlives the loop by overwriting a slot or map entry, so earlier
	// values become garbage while a region would keep them.
	replaced bool
}

type funcAnalysis struct {
	g     *flow.Graph
	fn    *ssa.Function
	sums  effects.Summaries
	nodes []*node
	byIns map[ssa.Instruction]*node
	ext   map[string]*node
	pts   map[ssa.Value]nset

	edges       map[[2]*node]*edgeInfo
	assumptions map[string]bool
	changed     bool
	callNodes   map[string]*node
	info        map[*ssa.Function]*freshInfo
	pesc        map[int][]escape
	pstores     map[[2]int]bool
	pheld       map[[2]int]bool
	pfresh      map[int]bool
	popen       map[int]bool
	blocks      map[*ssa.BasicBlock]*blockFacts
}

func appendUniq(s []int, v int) []int {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func newFuncAnalysis(g *flow.Graph, fn *ssa.Function, sums effects.Summaries, info map[*ssa.Function]*freshInfo) *funcAnalysis {
	fa := &funcAnalysis{
		g: g, fn: fn, sums: sums, info: info,
		byIns: map[ssa.Instruction]*node{}, ext: map[string]*node{},
		pts: map[ssa.Value]nset{}, edges: map[[2]*node]*edgeInfo{},
		assumptions: map[string]bool{}, callNodes: map[string]*node{},
		pesc: map[int][]escape{}, pstores: map[[2]int]bool{}, pheld: map[[2]int]bool{}, pfresh: map[int]bool{}, popen: map[int]bool{}, blocks: map[*ssa.BasicBlock]*blockFacts{},
	}
	for _, s := range g.AllocSitesIn(fn) {
		n := &node{id: len(fa.nodes), kind: s.Kind, label: s.Position, site: s, block: s.Instr.Block(), contents: nset{}, escSeen: map[string]bool{}, borrows: map[*node]string{}, typ: s.Value.Type()}
		if a, ok := s.Instr.(*ssa.Alloc); ok {
			if p, ok := a.Type().Underlying().(*gotypes.Pointer); ok {
				switch p.Elem().Underlying().(type) {
				case *gotypes.Struct, *gotypes.Array:
				default:
					n.cell = true
				}
			}
			// Stack slots are variables, not owners; so is the implicit
			// argument array of a variadic call.
			if !a.Heap || a.Comment == "varargs" {
				n.cell = true
			}
		}
		fa.nodes = append(fa.nodes, n)
		fa.byIns[s.Instr] = n
	}
	return fa
}

func (fa *funcAnalysis) external(key, label string, typ gotypes.Type) *node {
	if n, ok := fa.ext[key]; ok {
		return n
	}
	n := &node{id: -1, kind: "external", label: label, typ: typ, external: true, contents: nset{}, escSeen: map[string]bool{}, borrows: map[*node]string{}}
	fa.ext[key] = n
	return n
}

// trackedType reports whether a value of type t can carry a reference to
// allocated storage that this analysis models. Strings are not tracked: the
// storage behind a string is immutable and not an allocation site here.
func trackedType(t gotypes.Type) bool {
	return tracked(t, 0)
}

func tracked(t gotypes.Type, depth int) bool {
	if t == nil || depth > 6 {
		return depth > 6
	}
	switch u := t.Underlying().(type) {
	case *gotypes.Basic:
		return u.Kind() == gotypes.UnsafePointer
	case *gotypes.Pointer, *gotypes.Slice, *gotypes.Map, *gotypes.Chan, *gotypes.Signature, *gotypes.Interface:
		return true
	case *gotypes.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if tracked(u.Field(i).Type(), depth+1) {
				return true
			}
		}
	case *gotypes.Array:
		return tracked(u.Elem(), depth+1)
	case *gotypes.Tuple:
		for i := 0; i < u.Len(); i++ {
			if tracked(u.At(i).Type(), depth+1) {
				return true
			}
		}
	}
	return false
}

func isUnsafePointer(t gotypes.Type) bool {
	b, ok := t.Underlying().(*gotypes.Basic)
	return ok && b.Kind() == gotypes.UnsafePointer
}

func (fa *funcAnalysis) get(v ssa.Value) nset {
	if v == nil {
		return nil
	}
	if s, ok := fa.pts[v]; ok {
		return s
	}
	var s nset
	switch x := v.(type) {
	case *ssa.Parameter:
		if trackedType(x.Type()) {
			n := fa.external("param:"+x.Name(), "parameter "+x.Name(), x.Type())
			for i, p := range fa.fn.Params {
				if p == x {
					n.param = i + 1
				}
			}
			s = nset{n: {}}
		}
	case *ssa.FreeVar:
		if trackedType(x.Type()) {
			s = nset{fa.external("free:"+x.Name(), "captured variable "+x.Name(), x.Type()): {}}
		}
	case *ssa.Global:
		s = nset{fa.external("global:"+x.String(), "global "+x.String(), x.Type()): {}}
	}
	if s == nil {
		s = nset{}
	}
	fa.pts[v] = s
	return s
}

func has(s nset, n *node) bool {
	_, ok := s[n]
	return ok
}

// reach returns s with everything that can be loaded through it, in any number
// of steps.
func reach(s nset) nset {
	out := nset{}
	var visit func(n *node)
	visit = func(n *node) {
		if !out.add(n) {
			return
		}
		for c := range n.contents {
			visit(c)
		}
		for b := range n.borrows {
			visit(b)
		}
	}
	for n := range s {
		visit(n)
	}
	return out
}

// leading returns the nodes from which a node that is a target can be loaded, in
// any number of steps, the targets included: leading(is)[n] holds exactly if is
// holds for a node of reach({n}). It looks at every reference once.
func (fa *funcAnalysis) leading(is func(*node) bool) nset {
	from := map[*node][]*node{}
	out := nset{}
	var due []*node
	add := func(n *node) {
		if out.add(n) {
			due = append(due, n)
		}
	}
	visit := func(n *node) {
		if is(n) {
			add(n)
		}
	}
	for _, n := range fa.nodes {
		visit(n)
		for c := range n.contents {
			from[c] = append(from[c], n)
		}
		for b := range n.borrows {
			from[b] = append(from[b], n)
		}
	}
	for _, n := range fa.ext {
		visit(n)
	}
	for len(due) > 0 {
		n := due[len(due)-1]
		due = due[:len(due)-1]
		for _, h := range from[n] {
			add(h)
		}
	}
	return out
}

// reachAs returns the nodes that a callee may find when it loads from an
// argument with the set s and that a value of type t can refer to.
func reachAs(s nset, t gotypes.Type) nset {
	out := nset{}
	for n := range reach(s) {
		if !has(s, n) && compatible(n.typ, t) {
			out.add(n)
		}
	}
	return out
}

// holderOf is the node for something that is not one of the arguments of call
// but leads to them. It is a variable of the callee, made anew by every call.
func (fa *funcAnalysis) holderOf(call ssa.Instruction, what string, idx int, held nset) *node {
	key := fmt.Sprintf("%s:%p:%d", what, call, idx)
	n := fa.callNodes[key]
	if n == nil {
		n = &node{id: len(fa.nodes), kind: "holder", label: fa.pos(call), block: call.Block(), cell: true, holder: true, contents: nset{}, escSeen: map[string]bool{}, borrows: map[*node]string{}}
		fa.nodes = append(fa.nodes, n)
		fa.callNodes[key] = n
		fa.changed = true
	}
	fa.store(call, nset{n: {}}, held, "held by callee")
	return n
}

func (fa *funcAnalysis) flowTo(dst ssa.Value, src nset) {
	if dst == nil || len(src) == 0 || !trackedType(dst.Type()) {
		return
	}
	if fa.get(dst).addAll(src) {
		fa.changed = true
	}
}

func (fa *funcAnalysis) pos(ins ssa.Instruction) string { return fa.g.Position(ins) }

func (fa *funcAnalysis) escapeSet(set nset, kind string, ins ssa.Instruction, detail string) {
	fa.leaves(set, escape{kind: kind, pos: fa.pos(ins), detail: detail})
}

func (fa *funcAnalysis) leaves(set nset, e escape) {
	key := e.kind + "@" + e.pos + e.detail
	for n := range set {
		if n.external {
			if fa.escapeParam(n, e) {
				fa.changed = true
			}
			continue
		}
		if n.escSeen[key] {
			continue
		}
		n.escSeen[key] = true
		n.esc = append(n.esc, e)
		fa.changed = true
	}
}

// escapeParam records that the storage of a parameter leaves the function.
func (fa *funcAnalysis) escapeParam(n *node, e escape) bool {
	if n.param == 0 || e.kind == escReturned || e.stored {
		return false
	}
	idx := n.param - 1
	if e.open {
		was := fa.popen[idx]
		fa.popen[idx] = true
		return !was
	}
	es, added := addReason(fa.pesc[idx], e)
	fa.pesc[idx] = es
	return added
}

func (fa *funcAnalysis) touch(set nset, ins ssa.Instruction) {
	if ins == nil || ins.Pos() == token.NoPos {
		return
	}
	for n := range set {
		if !n.external && ins.Pos() > n.lastUse {
			n.lastUse = ins.Pos()
		}
	}
}

// blockFacts is what store asks about a block, for every pair of a holder and a
// value.
type blockFacts struct {
	// dynamic: the block runs in a loop or under a condition.
	dynamic bool
	// loop has the blocks of the innermost loop around it.
	loop map[*ssa.BasicBlock]bool
}

func (fa *funcAnalysis) factsOf(b *ssa.BasicBlock) *blockFacts {
	if f := fa.blocks[b]; f != nil {
		return f
	}
	f := &blockFacts{dynamic: flow.BlockInLoop(b)}
	for _, p := range b.Preds {
		f.dynamic = f.dynamic || len(p.Succs) > 1
	}
	_, f.loop, _ = iterlife.InnermostLoop(b)
	fa.blocks[b] = f
	return f
}

// store models holder <- value.
func (fa *funcAnalysis) store(ins ssa.Instruction, holders, val nset, what string) {
	if len(val) == 0 {
		return
	}
	at := fa.factsOf(ins.Block())
	var held nset // what the values lead to, apart from those that are external
	// Sorted: the first of several escapes is the one that a report names.
	for _, h := range sortedNodes(holders) {
		if h.external {
			if h.param > 0 {
				if held == nil {
					own := nset{}
					for v := range val {
						if !v.external {
							own.add(v)
						}
					}
					held = reach(own)
				}
				for p := range held {
					k := [2]int{p.param - 1, h.param - 1}
					if p.param > 0 && !fa.pheld[k] {
						fa.pheld[k] = true
						fa.changed = true
					}
				}
				for v := range val {
					switch {
					case !v.external:
						if !fa.pfresh[h.param-1] {
							fa.pfresh[h.param-1] = true
							fa.changed = true
						}
					case v.param > 0:
						k := [2]int{v.param - 1, h.param - 1}
						if !fa.pstores[k] {
							fa.pstores[k] = true
							fa.changed = true
						}
					}
				}
			}
			kind := escParamMem
			if len(h.label) >= 6 && h.label[:6] == "global" {
				kind = escGlobal
			}
			fa.leaves(val, escape{kind: kind, pos: fa.pos(ins), detail: h.label, open: h.open, stored: h.param > 0})
			continue
		}
		for v := range val {
			if v.external {
				if _, ok := h.borrows[v]; !ok {
					h.borrows[v] = fa.pos(ins)
					fa.changed = true
				}
				continue
			}
			if h.contents.add(v) {
				fa.changed = true
			}
			k := [2]*node{h, v}
			ei := fa.edges[k]
			if ei == nil {
				ei = &edgeInfo{}
				fa.edges[k] = ei
			}
			if at.dynamic {
				ei.dynamic = true
			}
			if fa.replacing(ins, h, v) {
				ei.replaced = true
			}
		}
	}
}

func (fa *funcAnalysis) load(addr nset, t gotypes.Type) nset {
	out := nset{}
	// Sorted: childOf numbers new nodes in visiting order.
	for _, h := range sortedNodes(addr) {
		if h.external {
			out.add(h)
			continue
		}
		if h.holder {
			out.add(h)
			// The callee may have put anything else there as well.
			out.add(fa.external("held", "memory reached through a call's result", nil))
		}
		switch h.kind {
		case "call_child":
			// Anything reachable from a callee-owned child is another child.
			out.add(h)
		case "call_result":
			out.add(fa.childOf(h))
		}
		for c := range h.contents {
			if compatible(c.typ, t) {
				out.add(c)
			}
		}
		for b := range h.borrows {
			if compatible(b.typ, t) {
				out.add(b)
			}
		}
	}
	return out
}

// compatible reports whether a value of type t can have a reference to a node
// whose own references have the type nodeTyp. Go's type system keeps unrelated
// types apart, but a pointer or a slice may refer to a part of the node, and a
// struct holds references of several types. Interfaces, functions and unknown
// types match everything, and so does what went through unsafe.
func compatible(nodeTyp, t gotypes.Type) bool {
	if nodeTyp == nil || t == nil {
		return true
	}
	if anyPart(nodeTyp, func(a gotypes.Type) bool { return compatible(a, t) }) || anyPart(t, func(b gotypes.Type) bool { return compatible(nodeTyp, b) }) {
		return true
	}
	au, bu := nodeTyp.Underlying(), t.Underlying()
	switch au.(type) {
	case *gotypes.Interface:
		return true
	case *gotypes.Map, *gotypes.Chan:
		// Nothing but the map or the channel itself refers to its storage.
		if _, ok := bu.(*gotypes.Pointer); ok {
			return false
		}
	}
	if isUnsafePointer(nodeTyp) || isUnsafePointer(t) {
		return true
	}
	switch b := bu.(type) {
	case *gotypes.Interface, *gotypes.Signature:
		return true
	case *gotypes.Pointer:
		arr, ok := b.Elem().Underlying().(*gotypes.Array)
		return flow.MayHold(nodeTyp, b.Elem()) || ok && flow.MayHold(nodeTyp, arr.Elem()) // converted from a slice
	case *gotypes.Slice:
		return flow.MayHold(nodeTyp, b.Elem())
	}
	return gotypes.IdenticalIgnoreTags(au, bu)
}

// anyPart reports whether f holds for a field, an element or a component of t.
func anyPart(t gotypes.Type, f func(gotypes.Type) bool) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Struct:
		for v := range u.Fields() {
			if f(v.Type()) {
				return true
			}
		}
	case *gotypes.Array:
		return f(u.Elem())
	case *gotypes.Tuple:
		for v := range u.Variables() {
			if f(v.Type()) {
				return true
			}
		}
	}
	return false
}

// childOf is the abstract callee-owned child of a producer's fresh result:
// a reference loaded out of the returned aggregate.
func (fa *funcAnalysis) childOf(h *node) *node {
	if h.child != nil {
		return h.child
	}
	c := &node{id: len(fa.nodes), kind: "call_child", typ: nil, label: "child of " + h.label, producer: h.producer, block: h.block, contents: nset{}, escSeen: map[string]bool{}, borrows: map[*node]string{}}
	fa.nodes = append(fa.nodes, c)
	h.child = c
	h.contents.add(c)
	fa.changed = true
	return c
}

// appendNode is the backing array an append may allocate when growing a
// slice of pointer-carrying elements.
func (fa *funcAnalysis) appendNode(ins ssa.Instruction) *node {
	key := fmt.Sprintf("append:%p", ins)
	if n, ok := fa.callNodes[key]; ok {
		return n
	}
	n := &node{id: len(fa.nodes), kind: "append", label: fa.pos(ins), block: ins.Block(), typ: ins.(ssa.Value).Type(), contents: nset{}, escSeen: map[string]bool{}, borrows: map[*node]string{}}
	fa.nodes = append(fa.nodes, n)
	fa.callNodes[key] = n
	return n
}

func appendHolds(t gotypes.Type) bool {
	if sl, ok := t.Underlying().(*gotypes.Slice); ok {
		return trackedType(sl.Elem())
	}
	return false
}

func (fa *funcAnalysis) run() {
	// Iterate to a true fixpoint: nodes are memoised per instruction and
	// every set only grows.
	for {
		fa.changed = false
		for _, b := range fa.fn.Blocks {
			for _, ins := range b.Instrs {
				fa.step(ins)
			}
		}
		if !fa.changed {
			break
		}
	}
	fa.unknownStores()
	fa.recordUses()
	fa.propagateCells()
}

// unknownStores treats a store through an address that the sets say nothing
// about as one into unknown memory. An address points somewhere: an empty set
// means that the analysis lost it, not that nothing is written.
func (fa *funcAnalysis) unknownStores() {
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			if st, ok := ins.(*ssa.Store); ok && len(fa.get(st.Addr)) == 0 {
				if _, null := st.Addr.(*ssa.Const); !null {
					fa.escapeSet(fa.get(st.Val), escUnknown, ins, "stored through an address that is not known")
				}
			}
		}
	}
}

// recordUses stamps every node with the latest source position at which a
// value pointing at it is an operand.
func (fa *funcAnalysis) recordUses() {
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			if _, ok := ins.(*ssa.DebugRef); ok {
				continue
			}
			for _, op := range ins.Operands(nil) {
				if op == nil || *op == nil {
					continue
				}
				if set, ok := fa.pts[*op]; ok {
					fa.touch(set, ins)
				}
			}
		}
	}
}

// propagateCells makes anything escaping through a variable cell escape
// for the values the cell carries.
func (fa *funcAnalysis) propagateCells() {
	// The via-cell suffix is applied once, so a cycle of cells has finitely
	// many escapes and this reaches a fixpoint.
	for {
		changed := false
		for _, n := range fa.nodes {
			if !n.cell {
				continue
			}
			for _, e := range n.esc {
				for c := range n.contents {
					detail := strings.TrimSuffix(e.detail, via)
					key := e.kind + "@" + e.pos + detail + "(via cell)"
					if c.escSeen[key] {
						continue
					}
					c.escSeen[key] = true
					c.esc = append(c.esc, escape{kind: e.kind, pos: e.pos, detail: detail + via, open: e.open, stored: e.stored})
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	// What leaves the function takes along the parameters that it leads to.
	for _, p := range fa.fn.Params {
		b := fa.ext["param:"+p.Name()]
		if b == nil {
			continue
		}
		holders := fa.leading(func(n *node) bool { return n == b })
		for _, n := range fa.nodes {
			if !has(holders, n) {
				continue
			}
			for _, e := range n.esc {
				fa.escapeParam(b, escape{kind: e.kind, pos: e.pos, detail: strings.TrimSuffix(e.detail, via) + via, open: e.open, stored: e.stored})
			}
		}
	}
}

func (fa *funcAnalysis) step(ins ssa.Instruction) {
	switch x := ins.(type) {
	case *ssa.Alloc, *ssa.MakeSlice, *ssa.MakeMap, *ssa.MakeChan:
		if n := fa.byIns[ins]; n != nil {
			fa.flowTo(x.(ssa.Value), nset{n: {}})
		}
	case *ssa.Phi:
		for _, e := range x.Edges {
			fa.flowTo(x, fa.get(e))
		}
	case *ssa.Convert:
		// Outside the type system the sets no longer say what a value is.
		if set := fa.get(x.X); len(set) > 0 && (isUnsafePointer(x.X.Type()) || isUnsafePointer(x.Type())) {
			fa.escapeSet(set, escUnknown, ins, "converted from or to unsafe.Pointer")
		}
		fa.flowTo(x, fa.get(x.X))
	case *ssa.ChangeType:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.ChangeInterface:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.MakeInterface:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.Slice:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.SliceToArrayPointer:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.FieldAddr:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.IndexAddr:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.Field:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.Index:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.TypeAssert:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.UnOp:
		switch x.Op {
		case token.MUL:
			addr := fa.get(x.X)
			fa.touch(addr, ins)
			fa.flowTo(x, fa.load(addr, x.Type()))
		case token.ARROW:
			fa.flowTo(x, nset{fa.external("recv", "value received from a channel", nil): {}})
		}
	case *ssa.Lookup:
		m := fa.get(x.X)
		fa.touch(m, ins)
		fa.flowTo(x, fa.load(m, x.Type()))
	case *ssa.Range:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.Next:
		fa.flowTo(x, fa.load(fa.get(x.Iter), x.Type()))
	case *ssa.Extract:
		fa.extract(x)
	case *ssa.Store:
		addr, val := fa.get(x.Addr), fa.get(x.Val)
		fa.touch(addr, ins)
		fa.touch(val, ins)
		fa.store(ins, addr, val, "store")
	case *ssa.MapUpdate:
		m := fa.get(x.Map)
		fa.touch(m, ins)
		fa.store(ins, m, fa.get(x.Key), "map key")
		fa.store(ins, m, fa.get(x.Value), "map value")
		// A map is a holder; ownership of values stored in it is the map's.
	case *ssa.Send:
		set := fa.get(x.X)
		fa.touch(set, ins)
		fa.escapeSet(set, escChannel, ins, "sent on a channel")
	case *ssa.Return:
		for _, r := range x.Results {
			set := fa.get(r)
			fa.touch(set, ins)
			fa.escapeSet(set, escReturned, ins, "returned to the caller")
		}
	case *ssa.Panic:
		set := fa.get(x.X)
		fa.escapeSet(set, escPanic, ins, "carried out as a panic value")
	case *ssa.MakeClosure:
		for _, b := range x.Bindings {
			set := fa.get(b)
			fa.touch(set, ins)
			fa.escapeSet(set, escClosure, ins, "captured by a closure")
		}
	case *ssa.Call:
		fa.call(x, x.Common(), "call")
	case *ssa.Go:
		fa.call(x, x.Common(), "go")
	case *ssa.Defer:
		fa.call(x, x.Common(), "defer")
	case *ssa.Select:
		for _, s := range x.States {
			if s.Send != nil {
				fa.escapeSet(fa.get(s.Send), escChannel, ins, "sent in a select")
			}
		}
		fa.flowTo(x, nset{fa.external("select", "value from a select", nil): {}})
	default:
		if v, ok := ins.(ssa.Value); ok && trackedType(v.Type()) {
			for _, op := range ins.Operands(nil) {
				if op != nil && *op != nil {
					fa.flowTo(v, fa.get(*op))
				}
			}
		}
	}
}

func (fa *funcAnalysis) extract(x *ssa.Extract) {
	if call, ok := x.Tuple.(*ssa.Call); ok {
		fa.flowTo(x, fa.callResult(call, x.Index))
		return
	}
	fa.flowTo(x, fa.get(x.Tuple))
}

func (fa *funcAnalysis) callNode(call *ssa.Call, idx int, callee *ssa.Function) *node {
	key := fmt.Sprintf("%p:%d", call, idx)
	if n, ok := fa.callNodes[key]; ok {
		return n
	}
	typ := call.Type()
	if results, ok := typ.(*gotypes.Tuple); ok {
		typ = results.At(idx).Type()
	}
	n := &node{id: len(fa.nodes), kind: "call_result", label: fa.g.Position(call), producer: callee, block: call.Block(), typ: typ, contents: nset{}, escSeen: map[string]bool{}, borrows: map[*node]string{}}
	fa.nodes = append(fa.nodes, n)
	fa.callNodes[key] = n
	return n
}

// callResult returns the points-to set of result idx of a call.
func (fa *funcAnalysis) callResult(call *ssa.Call, idx int) nset {
	c := call.Common()
	out := nset{}
	if b, ok := c.Value.(*ssa.Builtin); ok {
		if b.Name() == "append" && idx == 0 && len(c.Args) > 0 {
			out.addAll(fa.get(c.Args[0]))
			if appendHolds(call.Type()) {
				out.add(fa.appendNode(call))
			}
		}
		return out
	}
	typ := call.Type()
	if results, ok := typ.(*gotypes.Tuple); ok {
		typ = results.At(idx).Type()
	}
	callee := c.StaticCallee()
	if callee != nil {
		if fi := fa.info[callee]; fi != nil {
			if fi.fresh[idx] {
				out.add(fa.callNode(call, idx, callee))
			}
			for _, ai := range fi.params[idx] {
				if ai >= 0 && ai < len(c.Args) {
					out.addAll(fa.get(c.Args[ai]))
					out.addAll(reachAs(fa.get(c.Args[ai]), typ))
				}
			}
			for _, ai := range fi.holds[idx] {
				if ai >= 0 && ai < len(c.Args) && len(fa.get(c.Args[ai])) > 0 {
					out.add(fa.holderOf(call, "result", idx, fa.get(c.Args[ai])))
				}
			}
			if len(out) > 0 && !fi.other[idx] && !fi.openResults[idx] {
				return out
			}
			if !fi.settled && !fi.other[idx] {
				n := fa.external("open:"+callee.String(), "result of "+callee.String(), nil)
				n.open = true
				out.add(n)
				return out
			}
		}
		out.add(fa.external("call:"+callee.String(), "result of "+callee.String(), nil))
		return out
	}
	out.add(fa.external("call:dynamic", "result of a dynamic call", nil))
	return out
}

func (fa *funcAnalysis) call(ins ssa.Instruction, c *ssa.CallCommon, kind string) {
	callIns, _ := ins.(*ssa.Call)
	pos := fa.pos(ins)
	args := c.Args
	if c.IsInvoke() {
		// The receiver is not in Args.
		fa.touch(fa.get(c.Value), ins)
		fa.escapeSet(fa.get(c.Value), escUnknown, ins, "receiver of interface call "+c.Method.Name())
	}
	// Result flow for single-result calls (tuples flow through Extract).
	if callIns != nil {
		if _, isTuple := callIns.Type().Underlying().(*gotypes.Tuple); !isTuple {
			fa.flowTo(callIns, fa.callResult(callIns, 0))
		} else {
			fa.flowTo(callIns, nset{}) // tuple tracked per Extract
		}
	}
	if kind == "go" {
		for _, a := range args {
			fa.escapeSet(fa.get(a), escGoroutine, ins, "passed to a goroutine")
		}
		if !c.IsInvoke() {
			fa.escapeSet(fa.get(c.Value), escGoroutine, ins, "goroutine function value")
		}
		return
	}
	if bi, ok := c.Value.(*ssa.Builtin); ok {
		fa.builtin(ins, bi.Name(), args)
		return
	}
	callee := c.StaticCallee()
	if !c.IsInvoke() && callee == nil {
		for _, a := range args {
			fa.escapeSet(fa.get(a), escUnknown, ins, "argument of a dynamic call")
		}
		fa.escapeSet(fa.get(c.Value), escUnknown, ins, "dynamic call target")
		return
	}
	if c.IsInvoke() {
		sig, _ := c.Method.Type().(*gotypes.Signature)
		for i, a := range args {
			set := fa.get(a)
			if eff, ok := summary.IOContract(c.Method.Name(), sig); ok && i == 0 && eff.NonRetaining() && effects.RetainingImplementer(fa.g) == nil {
				fa.assume(set, ins, "io_no_retain")
				continue
			}
			fa.escapeSet(set, escUnknown, ins, "argument of interface method "+c.Method.Name())
		}
		return
	}
	name := callee.String()
	if fi := fa.info[callee]; fi != nil {
		for i, a := range args {
			set := fa.get(a)
			if len(set) == 0 {
				continue
			}
			fa.touch(set, ins)
			for _, e := range fi.esc[i] {
				fa.escapeSet(set, e.kind, ins, "callee "+name+": "+e.detail)
			}
			if fi.open[i] {
				fa.leaves(set, escape{kind: escUnknown, pos: pos, detail: "callee " + name + ": " + recursion, open: true})
			}
			for j := range args {
				k := [2]int{i, j}
				if j != i && fi.stores[k] {
					fa.store(ins, fa.inside(args[j]), reach(set), "stored by callee")
				}
				if j != i && fi.heldStores[k] {
					fa.store(ins, fa.inside(args[j]), nset{fa.holderOf(ins, "stored", i, set): {}}, "stored by callee")
				}
			}
			if fi.freshStores[i] {
				for h := range set {
					if !h.external && !h.cell && h.contents.add(fa.storedNode(ins, i, callee)) {
						fa.changed = true
					}
				}
			}
		}
		return
	}
	for i, a := range args {
		set := fa.get(a)
		if len(set) == 0 {
			continue
		}
		fa.touch(set, ins)
		if eff, ok := summary.Package(name); ok && eff.NonRetaining() {
			continue
		}
		if eff, ok := summary.Contract(name, i); ok && eff.NonRetaining() && effects.RetainingImplementer(fa.g) == nil {
			fa.assume(set, ins, "io_no_retain")
			continue
		}
		if callee.Signature.Recv() != nil && i >= 1 {
			if eff, ok := summary.IOContract(callee.Name(), callee.Signature); ok && i == 1 && eff.NonRetaining() && effects.RetainingImplementer(fa.g) == nil {
				fa.assume(set, ins, "io_no_retain")
				continue
			}
		}
		fa.escapeSet(set, escUnknown, ins, "callee "+name+" has no body in scope and no summary")
	}
	_ = pos
}

// inside returns the memory that a callee can store into through arg: what arg
// refers to, and the variables and holders that it leads to.
func (fa *funcAnalysis) inside(arg ssa.Value) nset {
	out := nset{}
	out.addAll(fa.get(arg))
	for n := range reach(out) {
		if n.cell {
			out.add(n)
		}
	}
	return out
}

// storedNode is the storage a callee allocates and stores into one of its
// arguments, owned by that argument's holder from then on.
func (fa *funcAnalysis) storedNode(call ssa.Instruction, param int, callee *ssa.Function) *node {
	key := fmt.Sprintf("stored:%p:%d", call, param)
	if n, ok := fa.callNodes[key]; ok {
		return n
	}
	n := &node{id: len(fa.nodes), kind: "call_child", label: "stored by " + callee.String() + " at " + fa.pos(call), producer: callee, block: call.Block(), contents: nset{}, escSeen: map[string]bool{}, borrows: map[*node]string{}}
	fa.nodes = append(fa.nodes, n)
	fa.callNodes[key] = n
	return n
}

func (fa *funcAnalysis) assume(set nset, ins ssa.Instruction, code string) {
	for n := range set {
		if !n.external {
			fa.assumptions[code] = true
		}
	}
	fa.touch(set, ins)
}

func (fa *funcAnalysis) builtin(ins ssa.Instruction, name string, args []ssa.Value) {
	switch name {
	case "append":
		if len(args) < 2 {
			return
		}
		dst := nset{}
		dst.addAll(fa.get(args[0]))
		if rv, ok := ins.(ssa.Value); ok && appendHolds(rv.Type()) {
			dst.add(fa.appendNode(ins))
		}
		fa.touch(dst, ins)
		for _, a := range args[1:] {
			set := fa.get(a)
			fa.touch(set, ins)
			if st, ok := a.Type().Underlying().(*gotypes.Slice); ok && len(args) == 2 {
				// append(dst, src...): elements of src move into dst.
				fa.store(ins, dst, fa.load(set, st.Elem()), "append spread")
				continue
			}
			fa.store(ins, dst, set, "append")
		}
	case "copy":
		if len(args) == 2 {
			fa.store(ins, fa.get(args[0]), fa.load(fa.get(args[1]), nil), "copy")
		}
	case "len", "cap", "clear", "min", "max", "delete", "print", "println", "close":
		for _, a := range args {
			fa.touch(fa.get(a), ins)
		}
	default:
		for _, a := range args {
			fa.escapeSet(fa.get(a), escUnknown, ins, "argument of builtin "+name)
		}
	}
}

func sortedNodes(s nset) []*node {
	out := make([]*node, 0, len(s))
	for n := range s {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b *node) int {
		return cmp.Or(cmp.Compare(a.id, b.id), cmp.Compare(a.label, b.label)) // external nodes share one id
	})
	return out
}

// replacing reports a loop store (not an append) of an in-loop allocation
// into a holder allocated outside that loop.
func (fa *funcAnalysis) replacing(ins ssa.Instruction, h, v *node) bool {
	switch ins.(type) {
	case *ssa.MapUpdate, *ssa.Store:
	default:
		return false
	}
	blocks := fa.factsOf(ins.Block()).loop
	if blocks == nil || h.block == nil || v.block == nil {
		return false
	}
	return blocks[v.block] && !blocks[h.block]
}

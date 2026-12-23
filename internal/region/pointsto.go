package region

import (
	"cmp"
	"fmt"
	"go/token"
	gotypes "go/types"
	"slices"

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
	detail string // what a report shows: the callees on the way, the root, via
	// root is the text of the instruction at which the storage leaves, without
	// the callees and variables on the way. It tells two escapes apart; detail,
	// which grows with every call on the way, never does.
	root string
	// via marks an escape through a variable.
	via bool
	// open marks an escape assumed for a recursion (summarise), not one seen.
	open bool
	// stored marks a store into a parameter's memory. The summary has those as
	// stores and heldStores.
	stored bool
	// at is the instruction of this function at which the storage leaves.
	at ssa.Instruction
}

// escapeKey is what makes an escape of a node one of its own.
type escapeKey struct {
	kind, pos, root   string
	via, open, stored bool
}

func (e escape) key() escapeKey { return escapeKey{e.kind, e.pos, e.root, e.via, e.open, e.stored} }

// throughVariable is e for what the variable that leaves leads to.
func (e escape) throughVariable() escape {
	if !e.via {
		e.via, e.detail = true, e.detail+via
	}
	return e
}

// throughCall is e, found in the summary of callee, for an argument of a call.
func (e escape) throughCall(callee, pos string, at ssa.Instruction) escape {
	e.pos, e.at, e.detail = pos, at, "callee "+callee+": "+e.detail
	return e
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
	// stored marks memory of a callee that a call stored somewhere (calleeMemory).
	stored bool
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
	escSeen  map[escapeKey]bool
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
	pother      map[int]bool
	popen       map[int]bool
	blocks      map[*ssa.BasicBlock]*blockFacts
	types       typeCache
	// unsettled: a callee is in a recursion that is still being summarised.
	unsettled bool
	// size is the number of references between nodes. They are only added, so
	// what a set leads to is the same as long as size and the set are.
	size   int
	led    map[ssa.Value]*ledTo
	stored map[storeKey]storeSizes
	// passed is what the function stored of its own into the memory of a
	// parameter. A load through any parameter may yield it again.
	passed nset
	// public is what others can load, and so change, while the function runs.
	public nset
	// exits are the instructions at which storage becomes public, publicAt what
	// is public when an instruction runs, publicFor the same by the exits before.
	exits     []ssa.Instruction
	publicAt  map[ssa.Instruction]nset
	publicFor map[string]nset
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
		pesc: map[int][]escape{}, pstores: map[[2]int]bool{}, pheld: map[[2]int]bool{}, pfresh: map[int]bool{}, pother: map[int]bool{}, popen: map[int]bool{}, blocks: map[*ssa.BasicBlock]*blockFacts{},
		types: typeCache{}, passed: nset{},
		led: map[ssa.Value]*ledTo{}, stored: map[storeKey]storeSizes{},
	}
	for _, c := range staticCallees(fn) {
		fa.unsettled = fa.unsettled || info[c] != nil && !info[c].settled
	}
	for _, s := range g.AllocSitesIn(fn) {
		n := &node{id: len(fa.nodes), kind: s.Kind, label: s.Position, site: s, block: s.Instr.Block(), contents: nset{}, escSeen: map[escapeKey]bool{}, borrows: map[*node]string{}, typ: s.Value.Type()}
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
	n := &node{id: -1, kind: "external", label: label, typ: typ, external: true, contents: nset{}, escSeen: map[escapeKey]bool{}, borrows: map[*node]string{}}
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
					n.contents = fa.passed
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
func reach(s nset) nset { return walk(s, false) }

// within is reach without what is only loaded through the memory of others.
func within(s nset) nset { return walk(s, true) }

func walk(s nset, own bool) nset {
	out := nset{}
	var visit func(n *node)
	visit = func(n *node) {
		if !out.add(n) || own && n.external {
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
		for c := range n.contents {
			from[c] = append(from[c], n)
		}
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

// ledTo is what an argument led to when it was last asked for.
type ledTo struct {
	size, own int
	nodes     nset
}

// ledFrom returns reach of the set of v.
func (fa *funcAnalysis) ledFrom(v ssa.Value) nset {
	s := fa.get(v)
	l := fa.led[v]
	if l == nil || l.size != fa.size || l.own != len(s) {
		l = &ledTo{size: fa.size, own: len(s), nodes: reach(s)}
		fa.led[v] = l
	}
	return l.nodes
}

// leadsTo returns everything that a callee may find when it loads through arg, in
// any number of steps, and what arg itself refers to.
func (fa *funcAnalysis) leadsTo(call ssa.Instruction, arg ssa.Value) nset {
	s := fa.ledFrom(arg)
	for n := range s {
		if !n.external && fa.isPublic(n, call) {
			out := fa.others()
			out.addAll(s)
			return out
		}
	}
	return s
}

// loadedAs returns the nodes that a callee may find when it loads from arg and
// that a value of type t can refer to.
func (fa *funcAnalysis) loadedAs(call ssa.Instruction, arg ssa.Value, t gotypes.Type) nset {
	s, out := fa.get(arg), nset{}
	for n := range fa.leadsTo(call, arg) {
		if !has(s, n) && fa.types.compatible(n.typ, t) {
			out.add(n)
		}
	}
	return out
}

// holderOf is the node for something that is not one of the arguments of call
// but leads to them, and with other to more. It is a variable of the callee, made
// anew by every call.
func (fa *funcAnalysis) holderOf(call ssa.Instruction, what string, idx int, held nset, other bool) *node {
	key := fmt.Sprintf("%s:%p:%d", what, call, idx)
	n := fa.callNodes[key]
	if n == nil {
		n = &node{id: len(fa.nodes), kind: "holder", label: fa.pos(call), block: call.Block(), cell: true, holder: true, contents: nset{}, escSeen: map[escapeKey]bool{}, borrows: map[*node]string{}}
		fa.nodes = append(fa.nodes, n)
		fa.callNodes[key] = n
		fa.changed = true
	}
	fa.store(call, nset{n: {}}, held, "held by callee")
	if other {
		fa.store(call, nset{n: {}}, fa.others(), "held by callee")
	}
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
	fa.leaves(set, escape{kind: kind, pos: fa.pos(ins), at: ins, detail: detail, root: detail})
}

func (fa *funcAnalysis) leaves(set nset, e escape) {
	key := e.key()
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
	// after has the blocks from which control can come to this one.
	after map[*ssa.BasicBlock]bool
	index map[ssa.Instruction]int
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
	f.after, f.index = map[*ssa.BasicBlock]bool{}, map[ssa.Instruction]int{}
	for due := slices.Clone(b.Preds); len(due) > 0; {
		p := due[len(due)-1]
		due = due[:len(due)-1]
		if !f.after[p] {
			f.after[p] = true
			due = append(due, p.Preds...)
		}
	}
	for i, ins := range b.Instrs {
		f.index[ins] = i
	}
	fa.blocks[b] = f
	return f
}

// store models holder <- value.
func (fa *funcAnalysis) store(ins ssa.Instruction, holders, val nset, what string) {
	if len(val) == 0 {
		return
	}
	at := fa.factsOf(ins.Block())
	var held nset // what the values lead to, themselves included
	// Sorted: the first of several escapes is the one that a report names.
	for _, h := range sortedNodes(holders) {
		if h.external {
			if h.param > 0 {
				if held == nil {
					held = within(val)
				}
				fa.storeInParam(h.param-1, val, held)
			}
			kind := escParamMem
			if len(h.label) >= 6 && h.label[:6] == "global" {
				kind = escGlobal
			}
			fa.leaves(val, escape{kind: kind, pos: fa.pos(ins), at: ins, detail: h.label, root: h.label, open: h.open, stored: h.param > 0})
			continue
		}
		for v := range val {
			fa.link(ins, h, v, at.dynamic)
		}
	}
}

// link records that h, a node of this function, holds a reference to v.
func (fa *funcAnalysis) link(ins ssa.Instruction, h, v *node, dynamic bool) {
	if v.external {
		if _, ok := h.borrows[v]; !ok {
			h.borrows[v] = fa.pos(ins)
			fa.changed = true
			fa.size++
		}
		return
	}
	if h.contents.add(v) {
		fa.changed = true
		fa.size++
	}
	k := [2]*node{h, v}
	ei := fa.edges[k]
	if ei == nil {
		ei = &edgeInfo{}
		fa.edges[k] = ei
	}
	ei.dynamic = ei.dynamic || dynamic
	ei.replaced = ei.replaced || fa.replacing(ins, h, v)
}

// storeInParam records that val, which leads to held, is stored in the memory of
// parameter j.
func (fa *funcAnalysis) storeInParam(j int, val, held nset) {
	note := func(m map[int]bool) {
		if !m[j] {
			m[j], fa.changed = true, true
		}
	}
	for n := range held {
		switch _, top := val[n]; {
		case n.param > 0:
			m := fa.pheld
			if top {
				m = fa.pstores
			}
			if k := [2]int{n.param - 1, j}; !m[k] {
				m[k], fa.changed = true, true
			}
		case n.external:
			if !n.open {
				note(fa.pother)
			}
		default:
			if top {
				note(fa.pfresh)
				if fa.passed.add(n) {
					fa.changed = true
					fa.size++
				}
			}
			if has(fa.public, n) {
				note(fa.pother)
			}
		}
	}
}

// lets reports whether others get at the storage by e. An assumed escape is no
// fact, one into a parameter's memory is the caller's to judge, and a result is
// not used here any more.
func (e escape) lets() bool { return !e.open && !e.stored && e.kind != escReturned }

// publish finds what others can load, at any time while the function runs.
func (fa *funcAnalysis) publish() {
	fa.publicAt, fa.publicFor = map[ssa.Instruction]nset{}, map[string]nset{}
	fa.public = fa.escaped(escape.lets)
	fa.exits = fa.exits[:0]
	seen := map[ssa.Instruction]bool{}
	for _, n := range fa.nodes {
		for _, e := range n.esc {
			if e.lets() && !seen[e.at] {
				seen[e.at] = true
				fa.exits = append(fa.exits, e.at)
			}
		}
	}
}

// escaped returns what the nodes with such an escape lead to.
func (fa *funcAnalysis) escaped(is func(escape) bool) nset {
	seen := nset{}
	for _, n := range fa.nodes {
		if slices.ContainsFunc(n.esc, is) {
			seen.add(n)
		}
	}
	return within(seen)
}

// isPublic reports whether others may have changed n when ins runs: its storage
// left before, at an instruction from which ins can be reached.
func (fa *funcAnalysis) isPublic(n *node, ins ssa.Instruction) bool {
	if !has(fa.public, n) {
		return false
	}
	if _, late := ins.(*ssa.Defer); late {
		return true // it runs when the function ends
	}
	set, ok := fa.publicAt[ins]
	if !ok {
		at, own := fa.factsOf(ins.Block()), ins.Block()
		key := make([]byte, len(fa.exits))
		before := map[ssa.Instruction]bool{}
		for i, e := range fa.exits {
			if at.after[e.Block()] || e.Block() == own && at.index[e] < at.index[ins] {
				key[i], before[e] = 1, true
			}
		}
		if set, ok = fa.publicFor[string(key)]; !ok {
			set = fa.escaped(func(e escape) bool { return e.lets() && before[e.at] })
			fa.publicFor[string(key)] = set
		}
		fa.publicAt[ins] = set
	}
	return has(set, n)
}

func (fa *funcAnalysis) load(ins ssa.Instruction, addr nset, t gotypes.Type) nset {
	out := nset{}
	// Sorted: childOf numbers new nodes in visiting order.
	for _, h := range sortedNodes(addr) {
		if h.external {
			out.add(h)
			for c := range h.contents {
				if fa.types.compatible(c.typ, t) {
					out.add(c)
				}
			}
			continue
		}
		if fa.isPublic(h, ins) {
			out.addAll(fa.others())
		}
		if h.holder {
			out.add(h)
			// The callee may have put anything else there as well.
			out.addAll(fa.others())
		}
		switch h.kind {
		case "call_child":
			// Anything reachable from a callee-owned child is another child.
			out.add(h)
		case "call_result":
			out.add(fa.childOf(h))
		}
		for c := range h.contents {
			if fa.types.compatible(c.typ, t) {
				out.add(c)
			}
		}
		for b := range h.borrows {
			if fa.types.compatible(b.typ, t) {
				out.add(b)
			}
		}
	}
	return out
}

// childOf is the abstract callee-owned child of a producer's fresh result:
// a reference loaded out of the returned aggregate.
func (fa *funcAnalysis) childOf(h *node) *node {
	if h.child != nil {
		return h.child
	}
	c := &node{id: len(fa.nodes), kind: "call_child", typ: nil, label: "child of " + h.label, producer: h.producer, block: h.block, contents: nset{}, escSeen: map[escapeKey]bool{}, borrows: map[*node]string{}}
	fa.nodes = append(fa.nodes, c)
	h.child = c
	h.contents.add(c)
	fa.changed = true
	fa.size++
	return c
}

// appendNode is the backing array an append may allocate when growing a
// slice of pointer-carrying elements.
func (fa *funcAnalysis) appendNode(ins ssa.Instruction) *node {
	key := fmt.Sprintf("append:%p", ins)
	if n, ok := fa.callNodes[key]; ok {
		return n
	}
	n := &node{id: len(fa.nodes), kind: "append", label: fa.pos(ins), block: ins.Block(), typ: ins.(ssa.Value).Type(), contents: nset{}, escSeen: map[escapeKey]bool{}, borrows: map[*node]string{}}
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
		fa.publish()
		for _, b := range fa.fn.Blocks {
			for _, ins := range b.Instrs {
				fa.step(ins)
			}
		}
		if !fa.changed {
			fa.unknownStores()
		}
		if !fa.changed {
			break
		}
	}
	fa.ownCalleeMemory()
	fa.recordUses()
	fa.propagateCells()
}

// unknownStores treats a store through an address that the sets say nothing
// about as one into unknown memory. An address points somewhere: an empty set
// means that the analysis lost it, not that nothing is written.
func (fa *funcAnalysis) unknownStores() {
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			switch x := ins.(type) {
			case *ssa.Store:
				fa.unknownStore(ins, x.Addr, fa.get(x.Val))
			case *ssa.MapUpdate:
				fa.unknownStore(ins, x.Map, fa.get(x.Key), fa.get(x.Value))
			case ssa.CallInstruction:
				c := x.Common()
				if bi, ok := c.Value.(*ssa.Builtin); ok {
					if bi.Name() == "copy" {
						fa.unknownStore(ins, c.Args[0], fa.load(ins, fa.get(c.Args[1]), elemOfCopy(c.Args[1])))
					}
					continue
				}
				fi := fa.info[c.StaticCallee()]
				if fi == nil {
					continue
				}
				for i, a := range c.Args {
					for j := range c.Args {
						if k := [2]int{i, j}; fi.stores[k] || fi.heldStores[k] {
							fa.unknownStore(ins, c.Args[j], fa.get(a))
						}
					}
				}
			}
		}
	}
}

func (fa *funcAnalysis) unknownStore(ins ssa.Instruction, addr ssa.Value, vals ...nset) {
	if _, null := addr.(*ssa.Const); null || len(fa.get(addr)) > 0 {
		return
	}
	const detail = "stored through an address that is not known"
	for _, val := range vals {
		// In a recursion the address may still turn up: no fact yet.
		fa.leaves(val, escape{kind: escUnknown, pos: fa.pos(ins), at: ins, detail: detail, root: detail, open: fa.unsettled})
	}
}

// ownCalleeMemory tells the memory that callees stored in an allocation of this
// function, which is a member of its region, from that in a variable, which
// carries what is in it as the variable does.
func (fa *funcAnalysis) ownCalleeMemory() {
	owned := nset{}
	var visit func(n *node)
	visit = func(n *node) {
		if owned.add(n) {
			for _, v := range fa.owned(n) {
				visit(v)
			}
		}
	}
	for _, n := range fa.nodes {
		if fa.candidate(n) && !n.stored {
			visit(n)
		}
	}
	for _, n := range fa.nodes {
		if n.stored && !has(owned, n) {
			n.cell = true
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
// for the values the cell carries. An allocation that escapes takes along the
// variables that it leads to; what it owns is in its region already.
func (fa *funcAnalysis) propagateCells() {
	// An escape goes through a variable once, so a cycle of cells has finitely
	// many and this reaches a fixpoint.
	done := map[*node]int{}
	for changed := true; changed; {
		changed = false
		for _, n := range fa.nodes {
			esc := n.esc[done[n]:]
			done[n] += len(esc)
			for _, e := range esc {
				e = e.throughVariable()
				key := e.key()
				for c := range n.contents {
					if c.escSeen[key] || !n.cell && fa.candidate(c) {
						continue
					}
					c.escSeen[key] = true
					c.esc = append(c.esc, e)
					changed = true
				}
			}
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
				fa.escapeParam(b, e.throughVariable())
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
		if isUnsafePointer(x.Type()) && !trackedType(x.X.Type()) {
			fa.flowTo(x, nset{fa.external("number", "memory at a number", nil): {}})
		}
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
			fa.flowTo(x, fa.load(ins, addr, x.Type()))
		case token.ARROW:
			fa.flowTo(x, nset{fa.external("recv", "value received from a channel", nil): {}})
		}
	case *ssa.Lookup:
		m := fa.get(x.X)
		fa.touch(m, ins)
		fa.flowTo(x, fa.load(ins, m, x.Type()))
	case *ssa.Range:
		fa.flowTo(x, fa.get(x.X))
	case *ssa.Next:
		fa.flowTo(x, fa.load(ins, fa.get(x.Iter), x.Type()))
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
	n := &node{id: len(fa.nodes), kind: "call_result", label: fa.g.Position(call), producer: callee, block: call.Block(), typ: typ, contents: nset{}, escSeen: map[escapeKey]bool{}, borrows: map[*node]string{}}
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
			return out
		}
		out.add(fa.external("builtin:"+b.Name(), "result of builtin "+b.Name(), nil))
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
				n := fa.callNode(call, idx, callee)
				out.add(n)
				if fi.otherHeld[idx] {
					fa.store(call, nset{n: {}}, fa.others(), "held by callee")
				}
			}
			for _, ai := range fi.params[idx] {
				if ai >= 0 && ai < len(c.Args) {
					out.addAll(fa.get(c.Args[ai]))
					out.addAll(fa.loadedAs(call, c.Args[ai], typ))
				}
			}
			for _, ai := range fi.holds[idx] {
				if ai >= 0 && ai < len(c.Args) && len(fa.get(c.Args[ai])) > 0 {
					out.add(fa.holderOf(call, "result", idx, fa.get(c.Args[ai]), fi.otherHeld[idx]))
				}
			}
			known := len(out) > 0
			if fi.shared[idx] {
				out.add(fa.calleeMemory(call, callee))
			}
			if known && !fi.other[idx] && !fi.openResults[idx] {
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
	if kind == "defer" && fa.factsOf(ins.Block()).loop != nil {
		for _, a := range args {
			fa.escapeSet(fa.get(a), escUnknown, ins, "argument of a deferred call, which runs after the loop")
		}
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
				fa.leaves(set, e.throughCall(name, pos, ins))
			}
			if fi.open[i] {
				e := escape{kind: escUnknown, detail: recursion, root: recursion, open: true}
				fa.leaves(set, e.throughCall(name, pos, ins))
			}
			for j := range args {
				k := [2]int{i, j}
				if fi.stores[k] {
					fa.storeByCallee(ins, args[j], fa.leadsTo(ins, a), storeKey{ins, i, j})
				}
				if fi.heldStores[k] {
					fa.storeByCallee(ins, args[j], nset{fa.holderOf(ins, "stored", i, set, fi.otherStores[j]): {}}, storeKey{ins, i + len(args), j})
				}
			}
			if fi.freshStores[i] {
				fa.storeByCallee(ins, a, nset{fa.calleeMemory(ins, callee): {}}, storeKey{ins, -1, i})
			}
			if fi.otherStores[i] {
				fa.storeByCallee(ins, a, fa.others(), storeKey{ins, -2, i})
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

// storeKey names one store by a callee, storeSizes what it was last done with.
type storeKey struct {
	call     ssa.Instruction
	val, arg int
}

type storeSizes struct{ holders, vals, size int }

// storeByCallee models that a callee stored val in memory that arg leads to: in
// what arg refers to, or in anything that can be loaded through it.
func (fa *funcAnalysis) storeByCallee(call ssa.Instruction, arg ssa.Value, val nset, key storeKey) {
	holders := fa.leadsTo(call, arg)
	// The sets of one store only grow. A store into the memory of others looks
	// at what the values lead to as well.
	sizes := storeSizes{holders: len(holders), vals: len(val)}
	for h := range holders {
		if h.external {
			sizes.size = fa.size
			break
		}
	}
	if fa.stored[key] == sizes && len(holders) > 0 {
		return
	}
	dynamic := fa.factsOf(call.Block()).dynamic
	fit := map[gotypes.Type][]*node{} // the values, by the type of the holder
	for _, h := range sortedNodes(holders) {
		if h.external {
			fa.store(call, nset{h: {}}, val, "stored by callee")
			continue
		}
		vs, ok := fit[h.typ]
		if !ok {
			for v := range val {
				if fa.canHold(h, v) {
					vs = append(vs, v)
				}
			}
			fit[h.typ] = vs
		}
		for _, v := range vs {
			// A load from callee memory yields that memory anyway.
			if h != v || !h.stored {
				fa.link(call, h, v, dynamic)
			}
		}
	}
	fa.stored[key] = sizes
}

// calleeMemory is memory that a callee allocated and that more than one way
// leads to after the call: through its arguments, one or several, and through
// its results. It is one node for all of it, so that what is stored in one way
// is found in the others. An allocation that holds it owns it from then on.
func (fa *funcAnalysis) calleeMemory(call ssa.Instruction, callee *ssa.Function) *node {
	key := fmt.Sprintf("stored:%p", call)
	n := fa.callNodes[key]
	if n == nil {
		n = &node{id: len(fa.nodes), kind: "call_child", label: "stored by " + callee.String() + " at " + fa.pos(call), producer: callee, block: call.Block(), stored: true, contents: nset{}, escSeen: map[escapeKey]bool{}, borrows: map[*node]string{}}
		fa.nodes = append(fa.nodes, n)
		fa.callNodes[key] = n
		fa.changed = true
	}
	return n
}

// others is memory that is not only of this function and its caller's making.
func (fa *funcAnalysis) others() nset {
	return nset{fa.external("others", "memory that others can reach", nil): {}}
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
				fa.store(ins, dst, fa.load(ins, set, st.Elem()), "append spread")
				continue
			}
			fa.store(ins, dst, set, "append")
		}
	case "copy":
		if len(args) == 2 {
			fa.store(ins, fa.get(args[0]), fa.load(ins, fa.get(args[1]), elemOfCopy(args[1])), "copy")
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

// elemOfCopy is the type of what copy takes out of its second argument.
func elemOfCopy(src ssa.Value) gotypes.Type {
	if st, ok := src.Type().Underlying().(*gotypes.Slice); ok {
		return st.Elem()
	}
	return gotypes.Typ[gotypes.Byte] // a string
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

package region

import (
	"fmt"
	"go/token"
	gotypes "go/types"
	"slices"
	"sort"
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
}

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
}

func (a *freshInfo) equal(b *freshInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.other) != len(b.other) || len(a.fresh) != len(b.fresh) || len(a.params) != len(b.params) || len(a.esc) != len(b.esc) || len(a.stores) != len(b.stores) || len(a.holds) != len(b.holds) || len(a.heldStores) != len(b.heldStores) || len(a.freshStores) != len(b.freshStores) {
		return false
	}
	for k, v := range a.esc {
		if len(v) != len(b.esc[k]) {
			return false
		}
	}
	for k := range a.stores {
		if !b.stores[k] {
			return false
		}
	}
	for k := range a.heldStores {
		if !b.heldStores[k] {
			return false
		}
	}
	for k, v := range a.holds {
		if !slices.Equal(v, b.holds[k]) {
			return false
		}
	}
	for k := range a.freshStores {
		if !b.freshStores[k] {
			return false
		}
	}
	for k := range a.other {
		if !b.other[k] {
			return false
		}
	}
	for k := range a.fresh {
		if !b.fresh[k] {
			return false
		}
	}
	for k, v := range a.params {
		w := b.params[k]
		if len(v) != len(w) {
			return false
		}
		for i := range v {
			if v[i] != w[i] {
				return false
			}
		}
	}
	return true
}

// freshResults derives the function's freshInfo from its returns.
func (fa *funcAnalysis) freshResults() *freshInfo {
	fi := &freshInfo{fresh: map[int]bool{}, other: map[int]bool{}, params: map[int][]int{}, holds: map[int][]int{}, esc: fa.pesc, stores: fa.pstores, heldStores: fa.pheld, freshStores: fa.pfresh}
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			ret, ok := ins.(*ssa.Return)
			if !ok {
				continue
			}
			for idx, r := range ret.Results {
				for n := range fa.pts[r] {
					if slices.ContainsFunc(n.esc, func(e escape) bool { return e.kind != escReturned }) {
						fi.other[idx] = true // others can reach it as well
					}
					switch {
					case n.cell:
					case n.external && n.param > 0:
						fi.params[idx] = appendUniq(fi.params[idx], n.param-1)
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
		pesc: map[int][]escape{}, pstores: map[[2]int]bool{}, pheld: map[[2]int]bool{}, pfresh: map[int]bool{},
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
	for n := range set {
		if n.external {
			if fa.escapeParam(n, escape{kind: kind, pos: fa.pos(ins), detail: detail}) {
				fa.changed = true
			}
			continue
		}
		key := kind + "@" + fa.pos(ins) + detail
		if n.escSeen[key] {
			continue
		}
		n.escSeen[key] = true
		n.esc = append(n.esc, escape{kind: kind, pos: fa.pos(ins), detail: detail})
		fa.changed = true
	}
}

// escapeParam records that the storage of a parameter leaves the function.
func (fa *funcAnalysis) escapeParam(n *node, e escape) bool {
	if n.param == 0 || e.kind == escReturned || e.kind == escParamMem {
		return false
	}
	idx := n.param - 1
	// Compare what happens, not the chain of callees it came through: recursion
	// lengthens that chain without end, and the summaries would never stabilise.
	for _, x := range fa.pesc[idx] {
		if x.kind == e.kind && rootDetail(x.detail) == rootDetail(e.detail) {
			return false
		}
	}
	fa.pesc[idx] = append(fa.pesc[idx], e)
	return true
}

// rootDetail drops the "callee f: " prefixes of an escape detail.
func rootDetail(detail string) string {
	for strings.HasPrefix(detail, "callee ") {
		_, rest, ok := strings.Cut(detail, ": ")
		if !ok {
			break
		}
		detail = rest
	}
	return detail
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

func (fa *funcAnalysis) dynamicBlock(b *ssa.BasicBlock) bool {
	if flow.BlockInLoop(b) {
		return true
	}
	for _, p := range b.Preds {
		if len(p.Succs) > 1 {
			return true
		}
	}
	return false
}

// store models holder <- value.
func (fa *funcAnalysis) store(ins ssa.Instruction, holders, val nset, what string) {
	if len(val) == 0 {
		return
	}
	for h := range holders {
		if h.external {
			if h.param > 0 {
				for v := range val {
					switch {
					case !v.external:
						if !fa.pfresh[h.param-1] {
							fa.pfresh[h.param-1] = true
							fa.changed = true
						}
						for p := range reach(nset{v: {}}) {
							k := [2]int{p.param - 1, h.param - 1}
							if p.param > 0 && !fa.pheld[k] {
								fa.pheld[k] = true
								fa.changed = true
							}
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
			fa.escapeSet(val, kind, ins, h.label)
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
			if fa.dynamicBlock(ins.Block()) {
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

// compatible reports whether a reference to storage typed nodeTyp can be
// read through a value of type t. Go's type system keeps unrelated element
// types apart; unsafe, interfaces and unknown types match everything.
func compatible(nodeTyp, t gotypes.Type) bool {
	if nodeTyp == nil || t == nil {
		return true
	}
	return compat(nodeTyp, t, 0)
}

func compat(a, b gotypes.Type, depth int) bool {
	if depth > 6 {
		return true
	}
	au, bu := a.Underlying(), b.Underlying()
	if _, ok := au.(*gotypes.Interface); ok {
		return true
	}
	if _, ok := bu.(*gotypes.Interface); ok {
		return true
	}
	if bb, ok := bu.(*gotypes.Basic); ok && bb.Kind() == gotypes.UnsafePointer {
		return true
	}
	if ab, ok := au.(*gotypes.Basic); ok && ab.Kind() == gotypes.UnsafePointer {
		return true
	}
	if _, ok := bu.(*gotypes.Signature); ok {
		return true
	}
	switch bt := bu.(type) {
	case *gotypes.Struct:
		for i := 0; i < bt.NumFields(); i++ {
			if compat(a, bt.Field(i).Type(), depth+1) {
				return true
			}
		}
		return false
	case *gotypes.Array:
		return compat(a, bt.Elem(), depth+1)
	case *gotypes.Tuple:
		for i := 0; i < bt.Len(); i++ {
			if compat(a, bt.At(i).Type(), depth+1) {
				return true
			}
		}
		return false
	case *gotypes.Slice:
		switch at := au.(type) {
		case *gotypes.Slice:
			return gotypes.Identical(at.Elem().Underlying(), bt.Elem().Underlying())
		case *gotypes.Pointer:
			if arr, ok := at.Elem().Underlying().(*gotypes.Array); ok {
				return gotypes.Identical(arr.Elem().Underlying(), bt.Elem().Underlying())
			}
		}
		return false
	case *gotypes.Pointer:
		if at, ok := au.(*gotypes.Pointer); ok {
			return gotypes.Identical(at.Elem().Underlying(), bt.Elem().Underlying())
		}
		return false
	}
	return gotypes.Identical(au, bu)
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
	const via = " (via variable cell)"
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
					c.esc = append(c.esc, escape{kind: e.kind, pos: e.pos, detail: detail + via})
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	// What leaves the function takes along the parameters that it leads to.
	for _, n := range fa.nodes {
		for b := range reach(nset{n: {}}) {
			for _, e := range n.esc {
				fa.escapeParam(b, escape{kind: e.kind, pos: e.pos, detail: strings.TrimSuffix(e.detail, via) + via})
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
			if len(out) > 0 && !fi.other[idx] {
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
					if !h.external && !h.cell {
						h.contents.add(fa.storedNode(callIns, i, callee))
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
func (fa *funcAnalysis) storedNode(call *ssa.Call, param int, callee *ssa.Function) *node {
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
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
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
	_, blocks, _ := iterlife.InnermostLoop(ins.Block())
	if blocks == nil || h.block == nil || v.block == nil {
		return false
	}
	return blocks[v.block] && !blocks[h.block]
}

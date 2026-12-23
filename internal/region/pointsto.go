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

	escapeKinds = 11 // how many there are
)

// escape is a way in which storage leaves the function. A node has one for each
// class: the kinds decide, and the texts are only for the report.
type escape struct {
	kind   string
	pos    string
	detail string // what a report shows: the callees on the way, the root, via
	// into is what holds the storage after a store: a package variable, a parameter or
	// a captured variable. It is nil if the storage leaves in another way, or into
	// something that need not be the same every time: the results of a callee, memory
	// that others can reach, one of several holders in a summary (summarised), or if a
	// reference on the way is only assumed.
	into ssa.Value
	// name is the label of into. Of several holders the first by name is kept.
	name string
	// more marks that the storage leaves into something else as well.
	more bool
	// via marks an escape through a variable.
	via bool
	// open marks an escape assumed for a recursion (summarise), not one seen.
	open bool
	// stored marks a store into a parameter's memory. The summary has those as
	// stores and heldStores.
	stored bool
}

// escapeClass is what the analysis tells apart. There are few, so a node, and a
// parameter in a summary, has few escapes, however many ways lead out.
type escapeClass struct {
	kind         string
	open, stored bool
}

func (e escape) class() escapeClass {
	if e.open {
		return escapeClass{open: true}
	}
	return escapeClass{kind: e.kind, stored: e.stored}
}

// holding is what tells two holders of storage apart.
type holding struct {
	kind string
	into ssa.Value
	via  bool
}

func (e escape) holding() holding { return holding{e.kind, e.into, e.via} }

// addEscape adds e to es, or to the one of its class. It reports whether the class
// is new or has more than one holder now for the first time: a node has none, one or
// several of a class, so it changes at most twice. Which of several is named does not
// depend on the order in which they come.
func addEscape(es []escape, e escape) ([]escape, bool) {
	for i := range es {
		x := &es[i]
		if x.class() != e.class() {
			continue
		}
		more := x.more || e.more || x.holding() != e.holding()
		added := more && !x.more
		if e.before(*x) {
			*x = e
		}
		x.more = more
		return es, added
	}
	return append(es, e), true
}

// before orders the holders of one class. One without a name comes last.
func (e escape) before(x escape) bool {
	if e.into == nil || x.into == nil {
		return e.into != nil
	}
	return cmp.Or(strings.Compare(e.name, x.name), compareBool(e.via, x.via)) < 0
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// anywhere is e without the name of the holder.
func (e escape) anywhere() escape {
	e.into, e.name = nil, ""
	return e
}

// summarised is e for a summary. That there are several holders is all it says of
// them, so that it changes at most twice, too. A caller takes none of them for one it
// knows.
func (e escape) summarised() escape {
	if e.more {
		return e.anywhere()
	}
	return e
}

// throughVariable is e for what the variable that leaves leads to.
func (e escape) throughVariable() escape {
	if !e.via {
		e.via, e.detail = true, e.detail+via
	}
	return e
}

// throughCall is e, found in the summary of callee, for a place in a call.
func (e escape) throughCall(callee, pos string, place int) escape {
	if place != itself(place/2) {
		e = e.anywhere() // it may be only one of the nodes that are there
	}
	e.pos, e.detail = pos, "callee "+callee+": "+e.detail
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
	// param is 1 + the place (itself, behind) of a parameter's storage.
	param int
	// behind is, for what a parameter refers to, the node of all that can be
	// loaded through that.
	behind *node
	// typ is the static type of values that point at the node.
	typ      gotypes.Type
	block    *ssa.BasicBlock
	external bool
	// of says what an external node stands for: an ssa.Value, a *ssa.Function for its
	// results, or the name of a class of memory.
	of any
	// open marks the assumed result of a recursion (summarise).
	open bool
	// cell marks a variable cell: a pointer-typed local whose address is
	// taken. A cell carries values; it does not own them.
	cell bool
	// holder marks what a call returns when that is not an argument but leads
	// to one, through any number of addresses. Nothing is known about the
	// layout, so a load yields the holder again besides what it holds.
	holder bool
	// opened: a callee returns something from behind the node, or lets it leave.
	opened bool

	contents nset
	esc      []escape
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
	// owner: the reference was seen, so h owns v. Without it, it is only assumed:
	// a callee stores somewhere behind an argument, or something from there. Such
	// a reference passes escapes on and casts doubt, but says nothing about which
	// node is a root and which one is owned by it.
	owner bool
}

// place names storage of a parameter, or of an argument in a call. A summary
// tells apart what the parameter itself refers to and what can be loaded through
// that: a callee that keeps p.next keeps a child and not the root.
//
// places are the two of parameter i.
func places(i int) [2]int { return [2]int{itself(i), behind(i)} }
func itself(i int) int    { return 2 * i }
func behind(i int) int    { return 2*i + 1 }

// deep is what the external node for all that is behind a parameter stands for.
type deep struct{ param *ssa.Parameter }

type funcAnalysis struct {
	g     *flow.Graph
	fn    *ssa.Function
	sums  effects.Summaries
	nodes []*node
	byIns map[ssa.Instruction]*node
	ext   map[any]*node
	pts   map[ssa.Value]nset

	edges       map[[2]*node]*edgeInfo
	assumptions map[string]bool
	changed     bool
	callNodes   map[string]*node
	info        map[*ssa.Function]*freshInfo
	// into is what the function stores in the memory of a parameter, by place.
	into   map[int]nset
	blocks map[*ssa.BasicBlock]*blockFacts
	types  typeCache
	// unsettled: a callee is in a recursion that is still being summarised.
	unsettled bool
	// links are the references between nodes, in the order in which they were
	// found. They are only added.
	links []link
	// led is what is behind an argument.
	led    map[ssa.Value]*argument
	stored map[storeKey]*storeDone
	// outside is how many holders and values a store by a callee had in memory
	// that is not of this function.
	outside map[storeKey][2]int
	// large are the large ones of stored.
	large []*storeDone
	// passed is what the function stored of its own into the memory of a
	// parameter. A load through any parameter may yield it again.
	passed nset
	// public is what others can load, and so change, while the function runs.
	public nset
	// exits are the instructions at which storage becomes public, publicAt what
	// is public when an instruction runs, publicFor the same by the exits before.
	exits     []*exit
	exitAt    map[ssa.Instruction]*exit
	publicAt  map[ssa.Instruction]nset
	publicFor map[string]nset
	// assumed is what leaves only as far as a recursion assumes it.
	assumed nset
	// assumedOf has, for a node, the ones to which it has an assumed reference only.
	assumedOf map[*node]nset
	// writes are the places whose memory the function, or a callee, may write to,
	// written the storage of its own that a callee may.
	writes  map[int]bool
	written nset
	// taken is what takenApart returns.
	taken nset
	// sure has the references that always returns.
	sure map[*node][]*node
}

// exit has the storage of this function that others get at when at runs.
type exit struct {
	at    ssa.Instruction
	nodes nset
	// params are the places of the parameters that they get at.
	params nset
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
		byIns: map[ssa.Instruction]*node{}, ext: map[any]*node{},
		pts: map[ssa.Value]nset{}, edges: map[[2]*node]*edgeInfo{},
		assumptions: map[string]bool{}, callNodes: map[string]*node{},
		into: map[int]nset{}, blocks: map[*ssa.BasicBlock]*blockFacts{},
		types: typeCache{}, passed: nset{}, writes: map[int]bool{}, written: nset{},
		exitAt: map[ssa.Instruction]*exit{}, led: map[ssa.Value]*argument{}, stored: map[storeKey]*storeDone{}, outside: map[storeKey][2]int{},
	}
	for _, c := range staticCallees(fn) {
		fa.unsettled = fa.unsettled || info[c] != nil && !info[c].settled
	}
	for _, s := range g.AllocSitesIn(fn) {
		n := &node{id: len(fa.nodes), kind: s.Kind, label: s.Position, site: s, block: s.Instr.Block(), contents: nset{}, borrows: map[*node]string{}, typ: s.Value.Type()}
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

func (fa *funcAnalysis) external(of any, label string, typ gotypes.Type) *node {
	if n, ok := fa.ext[of]; ok {
		return n
	}
	n := &node{id: -1, kind: "external", label: label, typ: typ, external: true, of: of, contents: nset{}, borrows: map[*node]string{}}
	fa.ext[of] = n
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
			n := fa.external(x, "parameter "+x.Name(), x.Type())
			for i, p := range fa.fn.Params {
				if p == x {
					n.param, n.contents = 1+itself(i), fa.passed
					n.behind = fa.external(deep{x}, "memory behind parameter "+x.Name(), x.Type())
					n.behind.param, n.behind.contents = 1+behind(i), fa.passed
				}
			}
			s = nset{n: {}}
		}
	case *ssa.FreeVar:
		if trackedType(x.Type()) {
			s = nset{fa.external(x, "captured variable "+x.Name(), x.Type()): {}}
		}
	case *ssa.Global:
		s = nset{fa.external(x, "global "+x.String(), x.Type()): {}}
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

// reached is a set of nodes with everything that they lead to. It grows with the
// set and with the references, and looks at each of them once.
type reached struct {
	nodes nset
	// own leaves out what is only loaded through the memory of others.
	own bool
	// links is how many of the references of the function are in it.
	links int
	// more are the new nodes to which a load adds something that is no reference yet.
	more []*node
}

// link is a reference from one node to another.
type link struct{ from, to *node }

func (r *reached) visit(n *node) {
	if !r.nodes.add(n) || r.own && n.external {
		return
	}
	if n.behind != nil || n.kind == "call_result" {
		r.more = append(r.more, n)
	}
	for c := range n.contents {
		r.visit(c)
	}
	for b := range n.borrows {
		r.visit(b)
	}
}

// grow adds s and what fa.links has more since the last time.
func (r *reached) grow(fa *funcAnalysis, s nset) nset {
	for _, l := range fa.links[r.links:] {
		if has(r.nodes, l.from) && !(r.own && l.from.external) {
			r.visit(l.to)
		}
	}
	r.links = len(fa.links)
	for n := range s {
		r.visit(n)
	}
	return r.nodes
}

// reach returns s with everything that can be loaded through it, in any number
// of steps.
func reach(s nset) nset { return walk(s, false) }

// within is reach without what is only loaded through the memory of others.
func within(s nset) nset { return walk(s, true) }

func walk(s nset, own bool) nset {
	r := reached{nodes: nset{}, own: own}
	for n := range s {
		r.visit(n)
	}
	return r.nodes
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

// at returns what a place of the parameters of a callee stands for in a call with
// args: what the argument refers to, or everything that the callee may find when it
// loads through that, in any number of steps.
func (fa *funcAnalysis) at(call ssa.Instruction, args []ssa.Value, place int) nset {
	arg := args[place/2]
	set := fa.get(arg)
	if place == itself(place/2) {
		return set
	}
	r := fa.led[arg]
	if r == nil {
		r = &argument{reached: reached{nodes: nset{}}, open: nset{}}
		fa.led[arg] = r
	}
	fa.growBehind(r, set)
	isPublic := func(s nset) bool {
		for n := range s {
			if !n.external && fa.isPublic(n, call) {
				return true
			}
		}
		return false
	}
	if !isPublic(set) && !isPublic(r.nodes) {
		return r.nodes
	}
	if len(r.open) < len(r.nodes) {
		r.open.addAll(r.nodes)
	}
	r.open.addAll(fa.others())
	return r.open
}

// argument is what is behind an argument of a call.
type argument struct {
	reached
	// of is how many nodes of the argument itself are in it.
	of int
	// open is the same with the memory of others.
	open nset
}

// growBehind adds to r what a load through a node of set yields, and everything
// that this leads to.
func (fa *funcAnalysis) growBehind(r *argument, set nset) {
	for r.of != len(set) || r.links != len(fa.links) || len(r.more) > 0 {
		out := nset{}
		var childless []*node
		if r.of != len(set) {
			r.of = len(set)
			for n := range set {
				switch {
				case n.behind != nil:
					out.add(n.behind)
				case n.external, n.holder, n.kind == "call_child":
					out.add(n)
				case n.kind == "call_result":
					childless = append(childless, n)
				}
				out.addAll(n.contents)
				for b := range n.borrows {
					out.add(b)
				}
			}
		} else {
			for _, l := range fa.links[r.links:] {
				if has(set, l.from) {
					out.add(l.to)
				}
			}
		}
		for _, n := range r.more {
			if n.behind != nil {
				out.add(n.behind)
			} else {
				childless = append(childless, n)
			}
		}
		r.more = nil
		slices.SortFunc(childless, func(a, b *node) int { return cmp.Compare(a.id, b.id) }) // childOf numbers new nodes
		for _, n := range childless {
			out.add(fa.childOf(n))
		}
		r.grow(fa, out)
	}
}

// loadedAs returns the nodes of at that a value of type t can refer to.
func (fa *funcAnalysis) loadedAs(call ssa.Instruction, args []ssa.Value, place int, t gotypes.Type) nset {
	out := nset{}
	for n := range fa.at(call, args, place) {
		if fa.types.refersTo(t, n) {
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
		n = &node{id: len(fa.nodes), kind: "holder", label: fa.pos(call), block: call.Block(), cell: true, holder: true, contents: nset{}, borrows: map[*node]string{}}
		fa.nodes = append(fa.nodes, n)
		fa.callNodes[key] = n
		fa.changed = true
	}
	fa.store(call, nset{n: {}}, held)
	if other {
		fa.store(call, nset{n: {}}, fa.others())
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
	fa.leaves(set, ins, escape{kind: kind, pos: fa.pos(ins), detail: detail})
}

// leaves records that what set refers to leaves at ins. What it leads to follows
// in spread.
func (fa *funcAnalysis) leaves(set nset, ins ssa.Instruction, e escape) {
	own := 0
	for n := range set {
		if !n.external {
			own++
		}
	}
	if own > 1 {
		e = e.anywhere() // only one of them is what leaves
	}
	for n := range set {
		if n.external && n.param == 0 {
			continue
		}
		var added bool
		if n.esc, added = addEscape(n.esc, e); added {
			fa.changed = true
		}
		if !e.lets() {
			continue
		}
		x := fa.exitAt[ins]
		if x == nil {
			x = &exit{at: ins, nodes: nset{}, params: nset{}}
			fa.exitAt[ins] = x
			fa.exits = append(fa.exits, x)
		}
		if n.external {
			x.params.add(n)
		} else if x.nodes.add(n) {
			fa.changed = true
		}
	}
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
func (fa *funcAnalysis) store(ins ssa.Instruction, holders, val nset) {
	fa.storeIn(ins, holders, val, true)
}

// write notes that memory that set refers to is written to, with a reference or with
// nil.
func (fa *funcAnalysis) write(set nset) {
	for n := range set {
		if n.param > 0 {
			fa.writes[n.param-1] = true
		}
	}
}

// storeIn is store, of something that is only assumed without seen.
func (fa *funcAnalysis) storeIn(ins ssa.Instruction, holders, val nset, seen bool) {
	if len(val) == 0 {
		return
	}
	at := fa.factsOf(ins.Block())
	// Sorted: the first of several escapes is the one that a report names.
	for _, h := range sortedNodes(holders) {
		if h.external {
			if h.param > 0 {
				fa.storeInParam(h.param-1, val)
			}
			kind := escParamMem
			if _, ok := h.of.(*ssa.Global); ok {
				kind = escGlobal
			}
			into, _ := h.of.(ssa.Value)
			if _, results := h.of.(*ssa.Function); results {
				into = nil
			}
			e := escape{kind: kind, pos: fa.pos(ins), detail: h.label, into: into, name: h.label, open: h.open, stored: h.param > 0}
			if !seen {
				e = e.anywhere()
			}
			fa.leaves(val, ins, e)
			continue
		}
		for v := range val {
			fa.addLink(ins, h, v, at.dynamic, seen)
		}
	}
}

// addLink records that h, a node of this function, holds a reference to v, as its
// owner if the reference is not only assumed.
func (fa *funcAnalysis) addLink(ins ssa.Instruction, h, v *node, dynamic, owner bool) {
	if v.external {
		if _, ok := h.borrows[v]; !ok {
			h.borrows[v] = fa.pos(ins)
			fa.changed = true
			fa.links = append(fa.links, link{h, v})
		}
		return
	}
	if h.contents.add(v) {
		fa.changed = true
		fa.links = append(fa.links, link{h, v})
	}
	k := [2]*node{h, v}
	ei := fa.edges[k]
	if ei == nil {
		ei = &edgeInfo{}
		fa.edges[k] = ei
	}
	ei.dynamic = ei.dynamic || dynamic
	ei.owner = ei.owner || owner
	ei.replaced = ei.replaced || fa.replacing(ins, h, v)
}

// storeInParam records that val is stored at place j of the parameters.
func (fa *funcAnalysis) storeInParam(j int, val nset) {
	if fa.into[j] == nil {
		fa.into[j] = nset{}
	}
	for n := range val {
		if fa.into[j].add(n) {
			fa.changed = true
		}
		if !n.external && fa.passed.add(n) {
			for _, p := range fa.fn.Params {
				if h := fa.ext[p]; h != nil {
					fa.links = append(fa.links, link{h, n}, link{h.behind, n})
				}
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
	fa.public = fa.shownBy(func(*exit) bool { return true })
}

// shownBy returns what the storage that leaves at such an exit leads to.
func (fa *funcAnalysis) shownBy(is func(*exit) bool) nset {
	out := nset{}
	for _, x := range fa.exits {
		if is(x) {
			out.addAll(x.nodes)
		}
	}
	return within(out)
}

// takenApart returns what others can reach while something else still runs here. They
// may load what it leads to and keep that, or overwrite it.
func (fa *funcAnalysis) takenApart() nset {
	var calls []ssa.Instruction
	for _, b := range fa.fn.Blocks {
		for _, ins := range b.Instrs {
			if c, ok := ins.(ssa.CallInstruction); ok {
				if _, ok := c.Common().Value.(*ssa.Builtin); !ok {
					calls = append(calls, ins)
				}
			}
		}
	}
	nodes, out := nset{}, nset{}
	for _, x := range fa.exits {
		if slices.ContainsFunc(calls, func(c ssa.Instruction) bool { return fa.comesAfter(c, x.at) }) {
			nodes.addAll(x.nodes)
			out.addAll(x.params)
		}
	}
	out.addAll(within(nodes))
	return out
}

// comesAfter reports whether ins may run after at.
func (fa *funcAnalysis) comesAfter(ins, at ssa.Instruction) bool {
	if _, late := ins.(*ssa.Defer); late {
		return true // it runs when the function ends
	}
	f, b := fa.factsOf(ins.Block()), at.Block()
	return f.after[b] || b == ins.Block() && f.index[at] < f.index[ins]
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
		key := make([]byte, len(fa.exits))
		before := map[*exit]bool{}
		for i, x := range fa.exits {
			if fa.comesAfter(ins, x.at) {
				key[i], before[x] = 1, true
			}
		}
		if set, ok = fa.publicFor[string(key)]; !ok {
			set = fa.shownBy(func(x *exit) bool { return before[x] })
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
			if h.behind != nil {
				out.add(h.behind)
			} else {
				out.add(h)
			}
			for c := range h.contents {
				if fa.types.refersTo(t, c) {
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
			if fa.types.refersTo(t, c) {
				out.add(c)
			}
		}
		for b := range h.borrows {
			if fa.types.refersTo(t, b) {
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
	c := &node{id: len(fa.nodes), kind: "call_child", typ: nil, label: "child of " + h.label, producer: h.producer, block: h.block, contents: nset{}, borrows: map[*node]string{}}
	fa.nodes = append(fa.nodes, c)
	h.child = c
	h.contents.add(c)
	fa.changed = true
	fa.links = append(fa.links, link{h, c})
	return c
}

// appendNode is the backing array an append may allocate when growing a
// slice of pointer-carrying elements.
func (fa *funcAnalysis) appendNode(ins ssa.Instruction) *node {
	key := fmt.Sprintf("append:%p", ins)
	if n, ok := fa.callNodes[key]; ok {
		return n
	}
	n := &node{id: len(fa.nodes), kind: "append", label: fa.pos(ins), block: ins.Block(), typ: ins.(ssa.Value).Type(), contents: nset{}, borrows: map[*node]string{}}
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
	fa.assumedOf = map[*node]nset{}
	for k, ei := range fa.edges {
		if !ei.owner {
			if fa.assumedOf[k[0]] == nil {
				fa.assumedOf[k[0]] = nset{}
			}
			fa.assumedOf[k[0]].add(k[1])
		}
	}
	fa.taken = fa.takenApart()
	fa.ownCalleeMemory()
	fa.recordUses()
	fa.spread()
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
				for i := range 2 * len(c.Args) {
					for j := range 2 * len(c.Args) {
						if k := [2]int{i, j}; (fi.stores[k] || fi.heldStores[k]) && !isNil(c.Args[j/2]) && len(fa.at(ins, c.Args, j)) == 0 {
							fa.storeNowhere(ins, fa.at(ins, c.Args, i))
						}
					}
				}
			}
		}
	}
}

func (fa *funcAnalysis) unknownStore(ins ssa.Instruction, addr ssa.Value, vals ...nset) {
	if isNil(addr) || len(fa.get(addr)) > 0 {
		return
	}
	for _, val := range vals {
		fa.storeNowhere(ins, val)
	}
}

func isNil(v ssa.Value) bool {
	_, null := v.(*ssa.Const)
	return null
}

func (fa *funcAnalysis) storeNowhere(ins ssa.Instruction, val nset) {
	const detail = "stored through an address that is not known"
	// In a recursion the address may still turn up: no fact yet.
	fa.leaves(val, ins, escape{kind: escUnknown, pos: fa.pos(ins), detail: detail, open: fa.unsettled})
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

// spread passes the escapes on: whoever gets at a node gets at everything that it
// leads to, through any reference and whoever owns it. For each class it starts at
// the nodes that leave directly and goes through what leads on from them.
//
// What matters of the holders behind a node is whether there is one, and which, or
// several (addEscape). So a node passes on the first two that get to it and no more:
// what it leads to has several by then. That looks at every reference at most twice.
// The holders go in the order of before, so the first is the same in any order of the
// stores.
//
// A node that is reached notes the escape, except from its owner: a region leaves as a
// whole with its root, and only what gets out besides is noted at a member. Nothing is
// lost by that. On a way to a member the last node that is no owner, or the start,
// notes the escape at the owner after it. That one is in the region of the member, or
// in another that then shares the member.
func (fa *funcAnalysis) spread() {
	nodes := slices.Clone(fa.nodes)
	for _, p := range fa.fn.Params {
		if n := fa.ext[p]; n != nil {
			nodes = append(nodes, n, n.behind)
		}
	}
	type start struct {
		n *node
		e escape
	}
	from := map[escapeClass][]start{}
	var classes []escapeClass
	for _, n := range nodes {
		for _, e := range n.esc {
			c := e.class()
			if from[c] == nil {
				classes = append(classes, c)
			}
			e = e.throughVariable()
			from[c] = append(from[c], start{n, e})
			if e.more && e.into != nil {
				// The others that hold n have no name any more.
				from[c] = append(from[c], start{n, e.anywhere()})
			}
		}
	}
	for _, class := range classes {
		slices.SortStableFunc(from[class], func(a, b start) int { return compareBool(b.e.before(a.e), a.e.before(b.e)) })
		first, second := map[*node]ssa.Value{}, nset{} // the holders that got to a node
		pass := func(n *node, into ssa.Value) bool {
			if one, ok := first[n]; ok {
				return one != into && second.add(n)
			}
			first[n] = into
			return true
		}
		for _, s := range from[class] {
			due := []start{s}
			for len(due) > 0 {
				n, e := due[len(due)-1].n, due[len(due)-1].e
				due = due[:len(due)-1]
				if !pass(n, e.into) {
					continue
				}
				assumed := fa.assumedOf[n]
				owner := fa.candidate(n)
				follow := func(c *node) {
					if c.external && c.param == 0 {
						return
					}
					e := e
					sure := !has(assumed, c)
					if !sure {
						e = e.anywhere()
					}
					if !owner || !sure || !fa.candidate(c) {
						c.esc, _ = addEscape(c.esc, e)
					}
					due = append(due, start{c, e})
				}
				for c := range n.contents {
					follow(c)
				}
				for b := range n.borrows {
					follow(b)
				}
			}
		}
		if class.open {
			fa.assumed = nset{}
			for n := range first {
				fa.assumed.add(n)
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
		if trackedType(x.Val.Type()) {
			fa.write(addr)
		}
		fa.store(ins, addr, val)
	case *ssa.MapUpdate:
		m := fa.get(x.Map)
		fa.touch(m, ins)
		fa.write(m)
		fa.store(ins, m, fa.get(x.Key))
		fa.store(ins, m, fa.get(x.Value))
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
	n := &node{id: len(fa.nodes), kind: "call_result", label: fa.g.Position(call), producer: callee, block: call.Block(), typ: typ, contents: nset{}, borrows: map[*node]string{}}
	fa.nodes = append(fa.nodes, n)
	fa.callNodes[key] = n
	return n
}

func open(set nset) {
	for n := range set {
		n.opened = true
	}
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
					fa.store(call, nset{n: {}}, fa.others())
				}
				kept := escape{kind: escRetains, pos: fa.pos(call), detail: "callee " + callee.String() + " lets others get at it"}
				if fi.kept[idx] {
					fa.leaves(nset{n: {}}, call, kept)
				}
				if fi.shared[idx] {
					// One allocation of the callee may be both. What gets at the
					// one gets at the other.
					m := fa.calleeMemory(call, callee)
					n.child = m
					fa.addLink(call, m, n, false, false)
				}
				if fi.keptBehind[idx] {
					fa.leaves(nset{fa.childOf(n): {}}, call, kept)
				}
			}
			for _, p := range fi.params[idx] {
				if p == itself(p/2) {
					out.addAll(fa.at(call, c.Args, p))
				} else {
					out.addAll(fa.loadedAs(call, c.Args, p, typ))
					open(fa.get(c.Args[p/2]))
				}
			}
			for _, p := range fi.holds[idx] {
				if held := fa.at(call, c.Args, p); len(held) > 0 {
					out.add(fa.holderOf(call, "result", idx, held, fi.otherHeld[idx]))
					if fi.fresh[idx] {
						fa.storeIn(call, nset{fa.callNode(call, idx, callee): {}}, held, false)
					}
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
		out.add(fa.external(callee, "result of "+callee.String(), nil))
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
			for _, p := range places(i) {
				if fi.writes[p] {
					at := fa.at(ins, args, p)
					fa.write(at)
					fa.written.addAll(at)
				}
				if p == behind(i) && (len(fi.esc[p]) > 0 || fi.open[p]) {
					open(set)
				}
				for _, e := range fi.esc[p] {
					fa.leaves(fa.at(ins, args, p), ins, e.throughCall(name, pos, p))
				}
				if fi.open[p] {
					e := escape{kind: escUnknown, detail: recursion, open: true}
					fa.leaves(fa.at(ins, args, p), ins, e.throughCall(name, pos, p))
				}
				for q := range 2 * len(args) {
					k := [2]int{p, q}
					if fi.stores[k] {
						fa.storeByCallee(storeKey{ins, p, q}, args, fa.at(ins, args, p))
					}
					if fi.heldStores[k] {
						if held := fa.at(ins, args, p); len(held) > 0 {
							fa.storeByCallee(storeKey{ins, p + 2*len(args), q}, args, nset{fa.holderOf(ins, "stored", p, held, fi.otherStores[q]): {}})
						}
					}
				}
				if fi.freshStores[p] {
					fa.storeByCallee(storeKey{ins, -1, p}, args, nset{fa.calleeMemory(ins, callee): {}})
				}
				if fi.otherStores[p] {
					fa.storeByCallee(storeKey{ins, -2, p}, args, fa.others())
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

// storeKey names one store by a callee: of what is at the place val, or of
// something else for a val that is none, into what is at the place into.
type storeKey struct {
	call      ssa.Instruction
	val, into int
}

// seen reports whether the store is known to the node: neither side is only
// somewhere behind an argument.
func (k storeKey) seen() bool {
	return k.into%2 == 0 && (k.val < 0 || k.val%2 == 0)
}

// storeDone says that every one of holders has a reference to each of vals that it
// has room for.
type storeDone struct {
	holders, vals nset
	dynamic       bool
	seen          bool
}

// largeStore is how many pairs make it worth to look for another store that did
// the same. In a function in which everything leads to everything there are many.
const largeStore = 1 << 10

// doneFor returns the pairs that are done and that a store of vals into holders
// has too, nil if it has nothing to add to them.
func (fa *funcAnalysis) doneFor(key storeKey, holders, vals nset, dynamic bool) *storeDone {
	within := func(d *storeDone) bool { return subset(holders, d.holders) && subset(vals, d.vals) }
	extends := func(d *storeDone) bool { return subset(d.holders, holders) && subset(d.vals, vals) }
	own := fa.stored[key]
	if own != nil && within(own) {
		return nil
	}
	isLarge := len(holders)*len(vals) >= largeStore
	if isLarge {
		for _, d := range fa.large {
			if (d.dynamic || !dynamic) && (d.seen || !key.seen()) && within(d) {
				fa.stored[key] = d
				return nil
			}
		}
		for _, d := range fa.large {
			if d.dynamic == dynamic && d.seen == key.seen() && extends(d) {
				fa.stored[key] = d
				return d
			}
		}
	}
	if own == nil || !extends(own) {
		own = &storeDone{holders: nset{}, vals: nset{}, dynamic: dynamic, seen: key.seen()}
		fa.stored[key] = own
	}
	if isLarge && !slices.Contains(fa.large, own) {
		fa.large = append(fa.large, own)
	}
	return own
}

func subset(s, of nset) bool {
	if len(s) > len(of) {
		return false
	}
	for n := range s {
		if !has(of, n) {
			return false
		}
	}
	return true
}

// storeByCallee models that a callee stored vals at a place of its parameters.
func (fa *funcAnalysis) storeByCallee(key storeKey, args []ssa.Value, vals nset) {
	holders := fa.at(key.call, args, key.into)
	others := nset{}
	for h := range holders {
		if h.external {
			others.add(h)
		}
	}
	// The sets of one store only grow: with the same sizes they are the same.
	if sizes := [2]int{len(others), len(vals)}; fa.outside[key] != sizes {
		fa.outside[key] = sizes
		fa.storeIn(key.call, others, vals, key.seen())
	}
	dynamic := fa.factsOf(key.call.Block()).dynamic
	done := fa.doneFor(key, holders, vals, dynamic)
	if done == nil {
		return
	}
	added := nset{}
	for v := range vals {
		if done.vals.add(v) {
			added.add(v)
		}
	}
	type fit struct {
		typ gotypes.Type // of the holder
		all bool
	}
	fits := map[fit][]*node{} // the values that a holder has room for
	for h := range holders {
		f := fit{h.typ, done.holders.add(h)}
		if h.external {
			continue
		}
		vs, ok := fits[f]
		if !ok {
			from := added
			if f.all {
				from = vals
			}
			for v := range from {
				if fa.canHold(h, v) {
					vs = append(vs, v)
				}
			}
			fits[f] = vs
		}
		for _, v := range vs {
			// A load from callee memory yields that memory anyway.
			if h != v || !h.stored {
				fa.addLink(key.call, h, v, dynamic, key.seen())
			}
		}
	}
}

// calleeMemory is memory that a callee allocated and that more than one way
// leads to after the call: through its arguments, one or several, and through
// its results. It is one node for all of it, so that what is stored in one way
// is found in the others. An allocation that holds it owns it from then on.
func (fa *funcAnalysis) calleeMemory(call ssa.Instruction, callee *ssa.Function) *node {
	key := fmt.Sprintf("stored:%p", call)
	n := fa.callNodes[key]
	if n == nil {
		n = &node{id: len(fa.nodes), kind: "call_child", label: "stored by " + callee.String() + " at " + fa.pos(call), producer: callee, block: call.Block(), stored: true, contents: nset{}, borrows: map[*node]string{}}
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
	case "clear", "delete":
		fa.write(fa.get(args[0]))
	}
	switch name {
	case "append":
		if len(args) < 2 {
			return
		}
		dst := nset{}
		dst.addAll(fa.get(args[0]))
		fa.write(dst)
		if rv, ok := ins.(ssa.Value); ok && appendHolds(rv.Type()) {
			dst.add(fa.appendNode(ins))
		}
		fa.touch(dst, ins)
		for _, a := range args[1:] {
			set := fa.get(a)
			fa.touch(set, ins)
			if st, ok := a.Type().Underlying().(*gotypes.Slice); ok && len(args) == 2 {
				// append(dst, src...): elements of src move into dst.
				fa.store(ins, dst, fa.load(ins, set, st.Elem()))
				continue
			}
			fa.store(ins, dst, set)
		}
	case "copy":
		if len(args) == 2 {
			fa.write(fa.get(args[0]))
			fa.store(ins, fa.get(args[0]), fa.load(ins, fa.get(args[1]), elemOfCopy(args[1])))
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

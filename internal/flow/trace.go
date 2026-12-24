package flow

import (
	"fmt"
	"go/token"
	gotypes "go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/summary"
)

// Mode selects how far a provenance walk goes.
type Mode int

const (
	// DeepMode follows values across call/return/go boundaries into
	// modelled callees. Used for allocation-site traces.
	DeepMode Mode = iota
	// LocalMode stops at call boundaries, recording call edges instead.
	// Used by effects summaries, which iterate those edges to a fixpoint.
	LocalMode
)

// Blocker is one reason a trace cannot support a release: an escape, an
// unmodelled use, or a limit. Any blocker makes the site unresolved.
type Blocker struct {
	Code   string
	Detail string
	Func   *ssa.Function
	Instr  ssa.Instruction
	Value  ssa.Value
	Path   []string
}

// Access is a modelled dereference of tracked storage.
type Access struct {
	Kind  string // load_scalar, load_ref, store_elem, write_through, recv
	Func  *ssa.Function
	Instr ssa.Instruction
	Value ssa.Value
}

// Spawn is a goroutine transfer of a tracked value.
type Spawn struct {
	Parent   *ssa.Function
	Instr    ssa.Instruction
	Callee   *ssa.Function
	ArgIndex int
	Value    ssa.Value
}

// CallEdge is a local-mode call boundary (or a deep-mode crossing).
type CallEdge struct {
	Kind     string // call, go, defer
	Instr    ssa.Instruction
	Caller   *ssa.Function
	Callee   *ssa.Function // nil if dynamic/unmodelled
	ArgIndex int
	Value    ssa.Value
	Result   ssa.Value // call result value, for kind=call
}

// ReturnEdge is a tracked value returned from a function.
type ReturnEdge struct {
	Func        *ssa.Function
	ResultIndex int
	Instr       *ssa.Return
	Value       ssa.Value
	Path        []string
}

// Capture is a tracked value bound into a closure environment.
type Capture struct {
	Closure      ssa.Value
	ClosureFunc  *ssa.Function
	Instr        *ssa.MakeClosure
	Binding      ssa.Value
	FreeVarIndex int
	Path         []string
}

// ChannelSend is a tracked reference value sent on a channel. The
// walker records it as a blocker (channel_reference_transfer) until
// the checker validates a closed single-sender/single-receiver
// unbuffered transfer; receiver values are enqueued either way so
// receiver accesses appear in the trace.
type ChannelSend struct {
	Func  *ssa.Function
	Instr *ssa.Send
	Chan  ssa.Value
	Value ssa.Value
	Path  []string
}

// Trace is the result of one provenance walk.
type Trace struct {
	Site         *AllocSite
	Mode         Mode
	Values       map[ssa.Value][]string
	Blockers     []Blocker
	Accesses     []Access
	Spawns       []Spawn
	Edges        []CallEdge
	Returns      []ReturnEdge
	Captures     []Capture
	ChannelSends []ChannelSend
	// Contracts records every point where an explicit external contract,
	// not an analysed body, decided how a call treats the tracked value.
	Contracts []ContractUse
	// enteredByCall holds the callees the deep walk entered through a
	// synchronous call, as opposed to the allocating function or a function
	// reached by a return or a spawn.
	enteredByCall map[*ssa.Function]bool
	// entered holds the functions in which the tracked value is made, or to
	// which a call returns it.
	entered map[*ssa.Function]bool
	starts  map[ssa.Value]bool
	// links are the steps of the walk, the ones to known values included, with
	// what each does to the number of loads (Loads).
	links []link
	loads map[ssa.Value]int
	// inside are the stores that the walk took for internal when it met them.
	// finalizeStores asks again when the walk knows every value.
	inside []walkedStore
}

type walkedStore struct {
	ins  *ssa.Store
	fn   *ssa.Function
	v    ssa.Value
	path []string
}

// ContractUse is one call whose effect on the tracked value was taken from
// a contract (issue #45 §4). Results that rest on it are conditional.
type ContractUse struct {
	Callee   string
	ArgIndex int
	Func     *ssa.Function
	Instr    ssa.Instruction
	Evidence summary.Evidence
	Source   string
}

// HasBlockerCode reports whether code was recorded.
func (t *Trace) HasBlockerCode(code string) bool {
	for _, b := range t.Blockers {
		if b.Code == code {
			return true
		}
	}
	return false
}

// PathString renders a provenance path.
func PathString(path []string) string { return strings.Join(path, " -> ") }

// FirstBlocker returns the first blocker, if any (BFS order, so roughly
// the shortest escape witness).
func (t *Trace) FirstBlocker() *Blocker {
	if len(t.Blockers) == 0 {
		return nil
	}
	return &t.Blockers[0]
}

type walkItem struct {
	v    ssa.Value
	path []string
}

// TraceFrom walks provenance from starts (value -> initial path).
// site may be nil for abstract origins (parameters).
func (g *Graph) TraceFrom(site *AllocSite, starts map[ssa.Value][]string, mode Mode) *Trace {
	return g.TraceCut(site, starts, mode, nil)
}

// TraceCut is TraceFrom without the uses for which cut reports true. What the
// full walk finds and the cut one does not is reachable only through those
// uses (issue #171: language-rule copies).
func (g *Graph) TraceCut(site *AllocSite, starts map[ssa.Value][]string, mode Mode, cut func(v ssa.Value, u Use) bool) *Trace {
	const maxValues = 20000
	tr := &Trace{Site: site, Mode: mode, Values: map[ssa.Value][]string{}, starts: map[ssa.Value]bool{}, entered: map[*ssa.Function]bool{}}
	var queue []walkItem
	var from ssa.Value
	var by ssa.Instruction
	enqueue := func(v ssa.Value, base []string, step string) {
		if v == nil {
			return
		}
		if g.hides(by, v) {
			return
		}
		tr.links = append(tr.links, link{from: from, to: v, by: by})
		if _, seen := tr.Values[v]; seen {
			return
		}
		p := append(append([]string{}, base...), step)
		tr.Values[v] = p
		queue = append(queue, walkItem{v: v, path: p})
	}
	// Start order decides the first path found, and so the witness reported.
	for _, v := range SortedValues(starts) {
		tr.Values[v], tr.starts[v] = starts[v], true
		if fn := v.Parent(); fn != nil {
			tr.entered[fn] = true
		}
		queue = append(queue, walkItem{v: v, path: starts[v]})
	}
	for len(queue) > 0 {
		if len(tr.Values) > maxValues {
			tr.addBlocker(Blocker{Code: "analysis_limit_exceeded", Detail: fmt.Sprintf("provenance exceeded %d values", maxValues)})
			break
		}
		it := queue[0]
		queue = queue[1:]
		v, path := it.v, it.path
		for _, u := range g.Uses[v] {
			if cut != nil && cut(v, u) {
				continue
			}
			from, by = v, u.Instr
			g.step(tr, v, path, u, enqueue)
		}
	}
	g.finalizeStores(tr)
	g.finalizeCaptures(tr)
	g.finalizeSyncSpawns(tr)
	return tr
}

// finalizeStores blocks a store of the tracked value whose address is among the
// followed values but may denote other memory as well (inside.go).
func (g *Graph) finalizeStores(tr *Trace) {
	for _, st := range tr.inside {
		if CarriesStorage(st.v.Type()) && !g.onlyFollowed(tr, st.ins.Addr) {
			tr.addBlocker(Blocker{Code: "store_escape", Detail: "tracked value stored through an address that may also denote memory that is not followed", Func: st.fn, Instr: st.ins, Value: st.v, Path: st.path})
		}
	}
}

func (tr *Trace) addBlocker(b Blocker) {
	for _, e := range tr.Blockers {
		if e.Code == b.Code && e.Instr == b.Instr {
			return
		}
	}
	tr.Blockers = append(tr.Blockers, b)
}

// finalizeCaptures blocks captures whose closure value is used anywhere
// other than as the direct target of a go statement. A closure passed to
// `go` transfers its captured provenance to the spawned function (the
// free variables were enqueued in deep mode); any other use — stored,
// returned, called synchronously, deferred — is an unresolved capture.
func (g *Graph) finalizeCaptures(tr *Trace) {
	seen := map[ssa.Value]bool{}
	for _, c := range tr.Captures {
		if seen[c.Closure] {
			continue
		}
		seen[c.Closure] = true
		uses := g.Uses[c.Closure]
		allGo := len(uses) > 0
		for _, u := range uses {
			if _, ok := u.Instr.(*ssa.Go); !ok {
				allGo = false
			}
		}
		if !allGo {
			tr.addBlocker(Blocker{
				Code:   "closure_capture_escape",
				Detail: fmt.Sprintf("tracked value captured by closure %s which is not solely spawned with go", c.ClosureFunc.String()),
				Func:   g.FuncOf(c.Instr),
				Instr:  c.Instr,
				Value:  c.Binding,
				Path:   c.Path,
			})
		}
	}
}

// finalizeSyncSpawns blocks a tracked value that a synchronous callee hands
// to a goroutine (a go statement, or a go-spawned closure capturing it). The
// callee returns while the goroutine may still read the storage, so a
// release chosen after the call (call_use) would precede that read: the
// transfer happens below the call, where the terminal-function analysis does
// not follow it (#92 OWN-001 residual). Fail closed with a named blocker.
func (g *Graph) finalizeSyncSpawns(tr *Trace) {
	for _, sp := range tr.Spawns {
		if tr.enteredByCall[sp.Parent] {
			tr.addBlocker(Blocker{Code: "spawn_in_sync_callee", Detail: fmt.Sprintf("synchronous callee %s hands the tracked value to a goroutine that may outlive the call", sp.Parent.String()), Func: sp.Parent, Instr: sp.Instr, Value: sp.Value})
		}
	}
	for _, c := range tr.Captures {
		if fn := g.FuncOf(c.Instr); fn != nil && tr.enteredByCall[fn] {
			tr.addBlocker(Blocker{Code: "spawn_in_sync_callee", Detail: fmt.Sprintf("synchronous callee %s captures the tracked value in a spawned closure that may outlive the call", fn.String()), Func: fn, Instr: c.Instr, Value: c.Binding, Path: c.Path})
		}
	}
}

type enqueuer func(v ssa.Value, base []string, step string)

func calleeOf(c *ssa.CallCommon) *ssa.Function {
	if mc, ok := c.Value.(*ssa.MakeClosure); ok {
		if fn, ok := mc.Fn.(*ssa.Function); ok {
			return fn
		}
		return nil
	}
	return c.StaticCallee()
}

func paramName(fn *ssa.Function, idx int) string {
	if fn != nil && idx >= 0 && idx < len(fn.Params) {
		if n := fn.Params[idx].Name(); n != "" {
			return n
		}
	}
	return fmt.Sprintf("arg%d", idx)
}

func (g *Graph) step(tr *Trace, v ssa.Value, path []string, u Use, enqueue enqueuer) {
	instr, fn := u.Instr, u.Func
	switch ins := instr.(type) {
	case *ssa.Return:
		for i, r := range ins.Results {
			if r == v {
				tr.Returns = append(tr.Returns, ReturnEdge{Func: fn, ResultIndex: i, Instr: ins, Value: v, Path: path})
				if tr.Mode == DeepMode {
					g.expandReturn(tr, fn, i, path, enqueue, ins)
				}
			}
		}
	case *ssa.Call:
		g.stepCall(tr, v, path, fn, ins, ins.Common(), "call", enqueue)
	case *ssa.Go:
		g.stepCall(tr, v, path, fn, ins, ins.Common(), "go", enqueue)
	case *ssa.Defer:
		tr.addBlocker(Blocker{Code: "deferred_use", Detail: "tracked value used by a deferred call (exceptional paths not modelled in v1)", Func: fn, Instr: instr, Value: v, Path: path})
		g.stepCall(tr, v, path, fn, ins, ins.Common(), "defer", enqueue)
	case *ssa.Send:
		if ins.X == v && TypeHasPointer(v.Type()) {
			tr.ChannelSends = append(tr.ChannelSends, ChannelSend{Func: fn, Instr: ins, Chan: ins.Chan, Value: v, Path: path})
			tr.addBlocker(Blocker{Code: "channel_reference_transfer", Detail: "reference value sent on a channel; ownership moves only under a validated single-sender/single-receiver unbuffered transfer", Func: fn, Instr: instr, Value: v, Path: path})
			if tr.Mode == DeepMode {
				if root, ok := g.ChannelRoot(ins.Chan); ok {
					if _, isMake := root.(*ssa.MakeChan); isMake {
						for _, rv := range g.ChannelRecvs(root) {
							enqueue(rv.Value, path, "channel recv in "+rv.Func.String())
						}
					}
				}
			}
		}
	case *ssa.Store:
		g.stepStore(tr, v, path, fn, ins, enqueue)
	case *ssa.UnOp:
		g.stepUnOp(tr, v, path, fn, ins, enqueue)
	case *ssa.IndexAddr:
		if ins.X == v {
			enqueue(ins, path, "elemptr "+DescribeValue(ins))
		}
	case *ssa.FieldAddr:
		if ins.X == v {
			enqueue(ins, path, "fieldptr "+DescribeValue(ins))
		}
	case *ssa.Field:
		if ins.X == v {
			enqueue(ins, path, "field "+DescribeValue(ins))
		}
	case *ssa.Index:
		if ins.X == v {
			enqueue(ins, path, "elem "+DescribeValue(ins))
		}
	case *ssa.Slice:
		if ins.X == v {
			enqueue(ins, path, "subslice "+DescribeValue(ins))
		}
	case *ssa.SliceToArrayPointer:
		if ins.X == v {
			enqueue(ins, path, "slice-to-arrayptr "+DescribeValue(ins))
		}
	case *ssa.Phi:
		enqueue(ins, path, "phi "+DescribeValue(ins))
	case *ssa.Extract:
		enqueue(ins, path, "extract "+DescribeValue(ins))
	case *ssa.ChangeType:
		if ins.X == v {
			enqueue(ins, path, "changetype "+DescribeValue(ins))
		}
	case *ssa.TypeAssert:
		if ins.X == v {
			enqueue(ins, path, "typeassert "+DescribeValue(ins))
		}
	case *ssa.Convert:
		if ins.X == v {
			if code, detail := conversionHazard(v.Type(), ins.Type()); code != "" {
				tr.addBlocker(Blocker{Code: code, Detail: detail, Func: fn, Instr: instr, Value: v, Path: path})
			}
			enqueue(ins, path, "convert "+DescribeValue(ins))
		}
	case *ssa.MakeInterface:
		if ins.X == v {
			tr.addBlocker(Blocker{Code: "interface_box", Detail: "tracked value boxed into an interface", Func: fn, Instr: instr, Value: v, Path: path})
			enqueue(ins, path, "interface "+DescribeValue(ins))
		}
	case *ssa.MakeClosure:
		cf, _ := ins.Fn.(*ssa.Function)
		for i, b := range ins.Bindings {
			if b == v {
				tr.Captures = append(tr.Captures, Capture{Closure: ins, ClosureFunc: cf, Instr: ins, Binding: v, FreeVarIndex: i, Path: path})
				if tr.Mode == DeepMode && cf != nil && !g.member[cf] {
					tr.addBlocker(Blocker{Code: "unmodelled_callee", Detail: fmt.Sprintf("tracked value captured by %s, which is not analysed", cf.String()), Func: fn, Instr: instr, Value: v, Path: path})
				}
				if tr.Mode == DeepMode && cf != nil && i < len(cf.FreeVars) {
					enqueue(cf.FreeVars[i], path, fmt.Sprintf("captured by %s", cf.String()))
				}
			}
		}
	case *ssa.MapUpdate:
		// A key is held by the map exactly as a value is.
		if ins.Key == v {
			tr.addBlocker(Blocker{Code: "store_to_map", Detail: "tracked value used as a map key", Func: fn, Instr: instr, Value: v, Path: path})
		}
		if ins.Value == v {
			tr.addBlocker(Blocker{Code: "store_to_map", Detail: "tracked value stored into a map", Func: fn, Instr: instr, Value: v, Path: path})
		}
	case *ssa.Lookup:
		if ins.X == v {
			enqueue(ins, path, "maplookup "+DescribeValue(ins))
		}
	case *ssa.Range:
		// An iterator over a tracked map (or string): the keys and values
		// it yields are copies of the entries, tracked through Next.
		if ins.X == v {
			enqueue(ins, path, "range "+DescribeValue(ins))
		}
	case *ssa.Next:
		if ins.Iter == v {
			enqueue(ins, path, "next "+DescribeValue(ins))
		}
	case *ssa.Panic:
		if ins.X == v {
			tr.addBlocker(Blocker{Code: "panic_escape", Detail: "tracked value used as a panic value", Func: fn, Instr: instr, Value: v, Path: path})
		}
	case *ssa.Select:
		tr.addBlocker(Blocker{Code: "select_participation", Detail: "tracked value participates in a select (transfer proof not modelled in v1)", Func: fn, Instr: instr, Value: v, Path: path})
	case *ssa.BinOp:
		// A comparison yields a boolean and arithmetic a number; neither has
		// a reference in it, because a reference that becomes a number is
		// blocked where it is converted. x + "" may be x itself.
		if ins.Op == token.ADD && isString(ins.Type()) {
			enqueue(ins, path, "concat "+DescribeValue(ins))
		}
	case *ssa.If, *ssa.DebugRef:
		// a condition, or a note for debuggers.
	case *ssa.MakeSlice, *ssa.MakeMap, *ssa.MakeChan:
		// tracked value used as a size/capacity operand.
	default:
		tr.addBlocker(Blocker{Code: "unmodelled_use", Detail: fmt.Sprintf("unmodelled use in %T", instr), Func: fn, Instr: instr, Value: v, Path: path})
	}
}

// Blockers of conversions that take a reference out of the type system. What
// happens to it afterwards cannot be followed: an integer goes through
// arithmetic and back, and memory seen as another type can give a reference
// away as a plain number.
const (
	ReferenceToInteger = "reference_to_integer"
	UnsafeConversion   = "unsafe_conversion"
)

// conversionHazard names what keeps the walk from following a reference of
// type from through a conversion to type to, or returns "".
func conversionHazard(from, to gotypes.Type) (code, detail string) {
	if _, ok := to.Underlying().(*gotypes.Interface); ok {
		return "interface_box", "tracked value converted to an interface (boxed)"
	}
	if !TypeHasPointer(from) {
		return "", "" // a number or a string: a copy, or a size
	}
	if b, ok := to.Underlying().(*gotypes.Basic); ok && b.Info()&gotypes.IsNumeric != 0 {
		return ReferenceToInteger, "tracked reference converted to an integer, which can be computed with and converted back"
	}
	if isUnsafePointer(from) || isUnsafePointer(to) {
		return UnsafeConversion, "tracked reference converted from or to unsafe.Pointer, so its memory can be read as another type"
	}
	return "", ""
}

func isUnsafePointer(t gotypes.Type) bool {
	b, ok := t.Underlying().(*gotypes.Basic)
	return ok && b.Kind() == gotypes.UnsafePointer
}

func (g *Graph) expandReturn(tr *Trace, fn *ssa.Function, idx int, path []string, enqueue enqueuer, ret *ssa.Return) {
	found := false
	for _, cs := range g.CallSites[fn] {
		if cs.Kind != "call" {
			continue
		}
		found = true
		if rv := g.ResultValue(cs.Instr, idx); rv != nil {
			tr.entered[cs.Caller] = true
			enqueue(rv, path, fmt.Sprintf("result%d -> %s", idx, cs.Caller.String()))
		}
	}
	if g.Prog.ScopeResult != nil && g.Prog.ScopeResult.LimitHit {
		tr.addBlocker(Blocker{Code: "analysis_limit_exceeded", Detail: fmt.Sprintf("tracked value returned from %s, and not every function was analysed", fn.String()), Func: fn, Instr: ret, Path: path})
	}
	switch {
	case !found:
		tr.addBlocker(Blocker{Code: "returned_to_unknown_caller", Detail: fmt.Sprintf("tracked value returned from %s but no modelled caller call site exists", fn.String()), Func: fn, Instr: ret, Path: path})
	case g.moreCallers(fn, func(cs CallSiteRef) bool { return cs.Kind == "call" }):
		tr.addBlocker(Blocker{Code: "returned_to_unknown_caller", Detail: fmt.Sprintf("tracked value returned from %s, which may have callers that are not modelled", fn.String()), Func: fn, Instr: ret, Path: path})
	}
}

func (g *Graph) stepStore(tr *Trace, v ssa.Value, path []string, fn *ssa.Function, ins *ssa.Store, enqueue enqueuer) {
	if ins.Addr == v {
		tr.Accesses = append(tr.Accesses, Access{Kind: "write_through", Func: fn, Instr: ins, Value: v})
		if ins.Val == v { // type T *T
			tr.inside = append(tr.inside, walkedStore{ins, fn, v, path})
		}
		return
	}
	if ins.Val != v {
		return
	}
	// The checks below ask whether the address may be a followed one. Whether it
	// must be is decided when the walk is complete.
	internal := func() {
		tr.Accesses = append(tr.Accesses, Access{Kind: "store_elem", Func: fn, Instr: ins, Value: v})
		tr.inside = append(tr.inside, walkedStore{ins, fn, v, path})
	}
	addr := ins.Addr
	base := RootOfAddr(addr)
	if _, ok := tr.Values[addr]; ok {
		internal()
		return
	}
	if _, ok := tr.Values[base]; ok {
		internal()
		return
	}
	// A store through a loop phi is still internal to the tracked
	// cohort when every phi input is nil, the tracked site value, or
	// recursively such a phi. This covers cyclic graphs whose closing
	// edge is stored through the head/tail phi after the build loop;
	// a phi also merging an external pointer remains an escape.
	if tr.isTrackedStoreBase(base) {
		internal()
		enqueue(base, path, "store base "+DescribeValue(base))
		return
	}
	// A store into a provably local variable slot (address-taken or
	// closure-captured local) is modelled: the slot itself becomes a
	// tracked value, so loads and captures of it are followed. If the
	// slot address escapes anywhere, this falls through to a blocker.
	if alloc, ok := addr.(*ssa.Alloc); ok && g.isVarSlot(alloc) {
		enqueue(alloc, path, "local slot "+DescribeValue(alloc))
		return
	}
	detail := "tracked value stored through an untracked address"
	switch base.(type) {
	case *ssa.Global:
		detail = "tracked value stored into a global"
	case *ssa.Parameter:
		detail = "tracked value stored through a parameter"
	case *ssa.Alloc:
		detail = "tracked value stored into an address-taken local (not modelled in v1)"
	case *ssa.Call:
		detail = "tracked value stored into an object returned by an untracked call"
	}
	tr.addBlocker(Blocker{Code: "store_escape", Detail: detail, Func: fn, Instr: ins, Value: v, Path: path})
}

// isTrackedStoreBase reports whether v denotes storage internal to
// the tracked cohort: a tracked value, a nil edge, or a phi (possibly
// nested or cyclic) all of whose inputs are internal.
func (tr *Trace) isTrackedStoreBase(v ssa.Value) bool {
	seen := map[ssa.Value]bool{}
	var rec func(v ssa.Value) bool
	rec = func(v ssa.Value) bool {
		if v == nil {
			return false
		}
		if _, ok := tr.Values[v]; ok {
			return true
		}
		if c, ok := v.(*ssa.Const); ok && c.IsNil() {
			return true
		}
		if tr.Site != nil && v == tr.Site.Value {
			return true
		}
		if seen[v] {
			return true // loop phi already being proved internal
		}
		seen[v] = true
		switch x := v.(type) {
		case *ssa.Phi:
			if len(x.Edges) == 0 {
				return false
			}
			for _, e := range x.Edges {
				if !rec(e) {
					return false
				}
			}
			return true
		case *ssa.ChangeType:
			return rec(x.X)
		case *ssa.ChangeInterface:
			return rec(x.X)
		case *ssa.Convert:
			return rec(x.X)
		case *ssa.UnOp:
			if x.Op == token.MUL {
				return rec(x.X)
			}
		case *ssa.IndexAddr:
			return rec(x.X)
		case *ssa.FieldAddr:
			return rec(x.X)
		case *ssa.Slice:
			return rec(x.X)
		}
		return false
	}
	return rec(v)
}

// isVarSlot reports whether alloc's address is used only as a local
// variable slot: loads, stores through it, closure bindings, phis and
// field/element addresses of the variable. Any other use (returned,
// passed, sent, stored) means the address escapes.
func (g *Graph) isVarSlot(alloc *ssa.Alloc) bool {
	uses := g.Uses[alloc]
	if len(uses) == 0 {
		return false
	}
	for _, u := range uses {
		switch ins := u.Instr.(type) {
		case *ssa.UnOp:
			if ins.Op != token.MUL { // load only; &slot escapes
				return false
			}
		case *ssa.Store:
			if ins.Addr != alloc {
				return false
			}
		case *ssa.MakeClosure, *ssa.Phi, *ssa.DebugRef, *ssa.FieldAddr, *ssa.IndexAddr:
			// allowed
		default:
			return false
		}
	}
	return true
}

func (g *Graph) stepUnOp(tr *Trace, v ssa.Value, path []string, fn *ssa.Function, ins *ssa.UnOp, enqueue enqueuer) {
	switch ins.Op {
	case token.MUL: // load *p
		if ins.X == v {
			if TypeHasPointer(ins.Type()) {
				tr.Accesses = append(tr.Accesses, Access{Kind: "load_ref", Func: fn, Instr: ins, Value: v})
				enqueue(ins, path, "load_ref "+DescribeValue(ins))
			} else {
				tr.Accesses = append(tr.Accesses, Access{Kind: "load_scalar", Func: fn, Instr: ins, Value: v})
			}
		}
	case token.AND: // &x
		if ins.X == v {
			enqueue(ins, path, "address-of "+DescribeValue(ins))
		}
	case token.ARROW: // <-ch
		if ins.X == v {
			tr.Accesses = append(tr.Accesses, Access{Kind: "recv", Func: fn, Instr: ins, Value: v})
			enqueue(ins, path, "recv "+DescribeValue(ins))
		}
	case token.NOT, token.SUB, token.XOR:
		// arithmetic on a scalar.
	default:
		tr.addBlocker(Blocker{Code: "unmodelled_use", Detail: "unmodelled unary operator " + ins.Op.String(), Func: fn, Instr: ins, Value: v, Path: path})
	}
}

func (g *Graph) stepCall(tr *Trace, v ssa.Value, path []string, fn *ssa.Function, instr ssa.Instruction, c *ssa.CallCommon, kind string, enqueue enqueuer) {
	var resultVal ssa.Value
	if kind == "call" {
		resultVal = g.ResultValue(instr, 0)
	}
	// Tracked value is the callee itself (closure invoked directly), and may
	// be an argument as well.
	if c.Value == v {
		tr.Edges = append(tr.Edges, CallEdge{Kind: kind, Instr: instr, Caller: fn, Value: v, ArgIndex: -1, Result: resultVal})
		if !slices.Contains(c.Args, v) {
			return
		}
	}
	// Builtins.
	if b, ok := c.Value.(*ssa.Builtin); ok {
		switch b.Name() {
		case "append":
			tr.addBlocker(Blocker{Code: "append_may_replace", Detail: "append may reuse or replace the backing store", Func: fn, Instr: instr, Value: v, Path: path})
			if resultVal != nil {
				enqueue(resultVal, path, "append result")
			}
		case "copy":
			// copy moves element values only: with pointer-free elements it
			// neither retains nor aliases the tracked backing store, and it
			// reads the source and writes the destination. Reference
			// elements would transfer references between stores, which is
			// not modelled.
			if elemHasPointer(v.Type()) || (len(c.Args) == 2 && elemHasPointer(c.Args[0].Type())) {
				tr.addBlocker(Blocker{Code: "unmodelled_builtin", Detail: "copy of reference-containing elements not modelled", Func: fn, Instr: instr, Value: v, Path: path})
				return
			}
			if len(c.Args) == 2 && c.Args[0] == v {
				tr.Accesses = append(tr.Accesses, Access{Kind: "store_elem", Func: fn, Instr: instr, Value: v})
			}
			if len(c.Args) == 2 && c.Args[1] == v {
				tr.Accesses = append(tr.Accesses, Access{Kind: "load_scalar", Func: fn, Instr: instr, Value: v})
			}
		case "clear":
			if elemHasPointer(v.Type()) {
				tr.addBlocker(Blocker{Code: "unmodelled_builtin", Detail: "clear of reference-containing elements not modelled", Func: fn, Instr: instr, Value: v, Path: path})
				return
			}
			tr.Accesses = append(tr.Accesses, Access{Kind: "store_elem", Func: fn, Instr: instr, Value: v})
		case "println", "print":
			if TypeHasPointer(v.Type()) {
				tr.addBlocker(Blocker{Code: "prints_reference", Detail: "tracked reference passed to print (pointer observability not modelled)", Func: fn, Instr: instr, Value: v, Path: path})
			}
		case "len", "cap", "real", "imag", "complex":
			// scalar metadata use.
		default:
			tr.addBlocker(Blocker{Code: "unmodelled_builtin", Detail: fmt.Sprintf("builtin %s not modelled in v1", b.Name()), Func: fn, Instr: instr, Value: v, Path: path})
		}
		return
	}
	// One value may fill several parameters; each one may treat it
	// differently, so every position is followed.
	var argIdxs []int
	for i, a := range c.Args {
		if a == v {
			argIdxs = append(argIdxs, i)
		}
	}
	if len(argIdxs) == 0 {
		argIdxs = []int{-1}
	}
	for _, argIdx := range argIdxs {
		g.stepArg(tr, v, path, fn, instr, c, kind, argIdx, resultVal, enqueue)
	}
}

// stepArg follows v through argument position argIdx of a non-builtin call
// (-1 when v is used by the call other than as an argument).
func (g *Graph) stepArg(tr *Trace, v ssa.Value, path []string, fn *ssa.Function, instr ssa.Instruction, c *ssa.CallCommon, kind string, argIdx int, resultVal ssa.Value, enqueue enqueuer) {
	callee := calleeOf(c)
	tr.Edges = append(tr.Edges, CallEdge{Kind: kind, Instr: instr, Caller: fn, Callee: callee, ArgIndex: argIdx, Value: v, Result: resultVal})
	if kind == "go" && argIdx >= 0 {
		tr.Spawns = append(tr.Spawns, Spawn{Parent: fn, Instr: instr, Callee: callee, ArgIndex: argIdx, Value: v})
	}
	if argIdx < 0 {
		return
	}
	if tr.Mode == LocalMode {
		return
	}
	if g.DropsSummary(callee) {
		tr.Accesses = append(tr.Accesses, Access{Kind: "call_use", Func: fn, Instr: instr, Value: v})
		return
	}
	// Deep mode: cross into the callee.
	if c.IsInvoke() {
		tr.addBlocker(Blocker{Code: "dynamic_call", Detail: "tracked value passed to a dynamically-dispatched (interface) call", Func: fn, Instr: instr, Value: v, Path: path})
		return
	}
	if callee == nil || !g.inScope(callee) || !g.member[callee] || len(callee.Blocks) == 0 {
		if callee != nil && g.applyContract(tr, v, fn, instr, callee, argIdx) {
			return
		}
		name := "unmodelled function"
		if callee != nil {
			name = callee.String()
		}
		tr.addBlocker(Blocker{Code: "unmodelled_callee", Detail: fmt.Sprintf("tracked value passed to %s, whose body is not modelled", name), Func: fn, Instr: instr, Value: v, Path: path})
		return
	}
	// A synchronous callee runs to completion before the call returns, so
	// every access it makes to the tracked storage happens at this call
	// instruction in the caller's order. Record it as an access of the
	// caller; otherwise a release point chosen from the caller's own
	// accesses can precede the call (#92 OWN-001). Deferred calls are
	// blocked separately (deferred_use); go calls are a transfer.
	if kind == "call" {
		if !slices.ContainsFunc(tr.Accesses, func(a Access) bool { return a.Kind == "call_use" && a.Instr == instr && a.Value == v }) {
			tr.Accesses = append(tr.Accesses, Access{Kind: "call_use", Func: fn, Instr: instr, Value: v})
		}
		if tr.enteredByCall == nil {
			tr.enteredByCall = map[*ssa.Function]bool{}
		}
		tr.enteredByCall[callee] = true
	}
	if argIdx < len(callee.Params) {
		p := callee.Params[argIdx]
		enqueue(p, path, fmt.Sprintf("%s arg%d -> %s.%s", kind, argIdx, callee.String(), paramName(callee, argIdx)))
	}
}

// elemHasPointer reports whether t is a slice, array or map whose element
// (or value) type contains pointers; other types are conservatively true.
func elemHasPointer(t gotypes.Type) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Slice:
		return TypeHasPointer(u.Elem())
	case *gotypes.Array:
		return TypeHasPointer(u.Elem())
	case *gotypes.Basic:
		return u.Kind() != gotypes.String && u.Kind() != gotypes.UntypedString
	}
	return true
}

// applyContract lets an explicit contract stand in for the body of an
// unanalysed callee. Only a contract that forbids retention and aliasing
// is usable, and the use is recorded so the result stays conditional. A
// contract never applies to a function whose body is analysed.
func (g *Graph) applyContract(tr *Trace, v ssa.Value, fn *ssa.Function, instr ssa.Instruction, callee *ssa.Function, argIdx int) bool {
	eff, ok := g.Prog.Contracts.Lookup(callee.String(), argIdx)
	if !ok || !eff.NonRetaining() || eff.Evidence == summary.EvidenceUnknown {
		return false
	}
	kind := "load_scalar"
	if eff.Write {
		kind = "store_elem"
	}
	tr.Accesses = append(tr.Accesses, Access{Kind: kind, Func: fn, Instr: instr, Value: v})
	tr.Contracts = append(tr.Contracts, ContractUse{Callee: callee.String(), ArgIndex: argIdx, Func: fn, Instr: instr, Evidence: eff.Evidence, Source: eff.Source})
	return true
}

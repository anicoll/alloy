// Package flow builds the SSA-level graph used by golife: functions in
// scope, a use index, call sites by callee, allocation sites, and a
// provenance walker that follows one abstract value through copies,
// slices, calls, returns, spawns and channel sends.
//
// The walker is deliberately fail-closed: any use it cannot classify is
// recorded as a Blocker, and callers must treat a trace with blockers
// as unresolved. It models values, not dynamic objects; a loop-carried
// allocation site therefore represents many objects (see lifetime).
package flow

import (
	"go/token"
	gotypes "go/types"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/load"
)

// Graph is the SSA world restricted to the analysed module(s).
type Graph struct {
	Prog       *load.Program
	Functions  []*ssa.Function // deterministic order
	funcOf     map[ssa.Instruction]*ssa.Function
	Uses       map[ssa.Value][]Use
	CallSites  map[*ssa.Function][]CallSiteRef
	closures   map[*ssa.Function][]*ssa.MakeClosure
	ModulePath string
	// member holds Functions as a set. A function in scope is missing only
	// when Scope.MaxFunctions cut the graph off.
	member map[*ssa.Function]bool
	fault  Fault // see ParseFault
	// plain is what Build makes of the same program, and unlisted holds the
	// closures that only this graph has and that are used other than by calling
	// them. Both are nil unless BuildDeclared made this graph.
	plain    *Graph
	unlisted map[*ssa.Function]bool

	openingsOnce sync.Once
	openings     map[token.Pos]token.Pos // see variadicLine

	hiddenMu sync.Mutex
	hidden   map[ssa.Value]bool // see FaultHidden
}

// Use is one instruction operand occurrence.
type Use struct {
	Instr ssa.Instruction
	Func  *ssa.Function
}

// CallSiteRef is a call/go/defer instruction targeting a static callee.
type CallSiteRef struct {
	Instr  ssa.Instruction
	Common *ssa.CallCommon
	Kind   string // "call", "go", "defer"
	Caller *ssa.Function
}

// AllocSite is one abstract allocation instruction.
type AllocSite struct {
	ID string
	// Key is the canonical static allocation identity (issue #118,
	// B7). It carries the package, file, line, column, kind, function
	// and per-function ordinal, so two allocations on one line and
	// generic instantiations sharing a source position are distinct.
	// ID and Position are its legacy string renderings; joins that
	// need identity must use Key, not parse those strings.
	Key      allocid.ID
	Kind     string // make_slice, alloc, make_map, make_chan
	Object   string // human description, e.g. "slice backing store"
	Value    ssa.Value
	Instr    ssa.Instruction
	Function *ssa.Function
	Position string
	InLoop   bool
	// ProfileLine is the line that a heap profile charges the allocation to
	// when that is not the line of Position, and otherwise 0. See variadicLine.
	ProfileLine int
}

// Build constructs the graph for the loaded program. Scope is the root
// packages plus same-module static callees and nested closures found in
// them, discovered transitively. Calls outside that scope have no body
// here and are treated as unmodelled by the walker.
func Build(p *load.Program) *Graph { return build(p, nil) }

// BuildDeclared is Build with every function that the loaded packages can run
// (Runnable), also those that no static call reaches: a method may be called
// through an interface, and code that is not loaded may call an exported one.
// It leaves p as it is.
func BuildDeclared(p *load.Program) *Graph {
	plain, own := *p, *p
	g := build(&own, Runnable(p).Functions)
	g.plain, g.unlisted = build(&plain, nil), map[*ssa.Function]bool{}
	for _, fn := range g.Functions {
		if fn.Parent() != nil && g.usedAsValue(fn) {
			g.unlisted[fn] = true
		}
	}
	return g
}

// StaticallyReached reports whether Build has fn too, so that the commands
// which rewrite look at it.
func (g *Graph) StaticallyReached(fn *ssa.Function) bool {
	return g.plain == nil || g.plain.member[fn]
}

// moreCallers reports whether fn may have callers that CallSites does not list,
// where accept says which kinds of call matter. The functions that BuildDeclared
// adds bring calls with them. Where Build saw no call of fn, such a call would
// otherwise turn "called by unknown code" into "called here and nowhere else".
// That holds only for a closure that nothing but a call uses.
func (g *Graph) moreCallers(fn *ssa.Function, accept func(CallSiteRef) bool) bool {
	if g.plain == nil || slices.ContainsFunc(g.plain.CallSites[fn], accept) {
		return false
	}
	return fn.Parent() == nil || g.plain.member[fn] || g.unlisted[fn]
}

// usedAsValue reports whether v, a function or a closure, is used other than by
// calling it.
func (g *Graph) usedAsValue(v ssa.Value) bool {
	for _, use := range g.Uses[v] {
		switch ins := use.Instr.(type) {
		case ssa.CallInstruction:
			if ins.Common().Value != v || slices.Contains(ins.Common().Args, v) {
				return true
			}
		case *ssa.MakeClosure:
			if ins.Fn != v || slices.Contains(ins.Bindings, v) || g.usedAsValue(ins) {
				return true
			}
		case *ssa.DebugRef:
		default:
			return true
		}
	}
	return false
}

func build(p *load.Program, extra []*ssa.Function) *Graph {
	g := &Graph{
		Prog:       p,
		funcOf:     map[ssa.Instruction]*ssa.Function{},
		Uses:       map[ssa.Value][]Use{},
		CallSites:  map[*ssa.Function][]CallSiteRef{},
		closures:   map[*ssa.Function][]*ssa.MakeClosure{},
		ModulePath: p.ModulePath,
	}
	g.fault, _ = ParseFault(p.Options.Fault) // the command that set it has checked it
	inScope := map[*ssa.Function]bool{}
	g.member = inScope
	excluded := map[*ssa.Function]bool{}
	scopeRes := load.NewScopeResult(p.Scope)
	rootsDone := false
	var queue []*ssa.Function
	add := func(fn *ssa.Function) {
		if fn == nil || inScope[fn] {
			return
		}
		if fn.TypeParams() != nil && fn.Origin() == nil {
			return // generic origin: instances are added via call sites
		}
		if rootsDone && p.Scope.MaxFunctions > 0 && len(inScope) >= p.Scope.MaxFunctions {
			if !excluded[fn] {
				excluded[fn] = true
				scopeRes.LimitHit = true
				scopeRes.Exclude(p.OriginOf(pkgOf(fn)), true)
			}
			return
		}
		inScope[fn] = true
		queue = append(queue, fn)
	}
	// reach adds fn when it is in scope and otherwise records it as
	// reachable but unanalysed, so exclusions are reported, not silent.
	reach := func(fn *ssa.Function) {
		if fn == nil {
			return
		}
		if g.inScope(fn) {
			add(fn)
			return
		}
		if pkg := pkgOf(fn); pkg != "" && !excluded[fn] && !(fn.TypeParams() != nil && fn.Origin() == nil) {
			excluded[fn] = true
			scopeRes.Exclude(p.OriginOf(pkg), false)
		}
	}
	for _, rp := range p.Roots {
		// Member order fixes the discovery order, and with it the order of
		// Uses, CallSites and which functions fall past MaxFunctions.
		for _, name := range slices.Sorted(maps.Keys(rp.Members)) {
			if fn, ok := rp.Members[name].(*ssa.Function); ok {
				// Generic origins have no dynamic instances of their
				// own; their instantiations are discovered through
				// static call sites. Including origins would report
				// each generic allocation twice (once per instance,
				// once unreachably).
				if fn.TypeParams() != nil && fn.Origin() == nil {
					continue
				}
				add(fn)
			}
		}
	}
	for _, fn := range extra {
		// Runnable also lists the initialisers of loaded dependencies. A bound
		// method or a thunk has no package.
		if pkgOf(fn) == "" || g.inScope(fn) {
			add(fn)
		}
	}
	rootsDone = true
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		g.Functions = append(g.Functions, fn)
		if fn.Blocks == nil {
			continue
		}
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				g.funcOf[instr] = fn
				for _, op := range instr.Operands(nil) {
					if op != nil && *op != nil {
						g.Uses[*op] = append(g.Uses[*op], Use{Instr: instr, Func: fn})
						// Any in-scope function referenced as a value
						// (nested func literals passed as arguments,
						// generic instantiations) is reachable code:
						// discover it even without a static call edge.
						if fv, ok := (*op).(*ssa.Function); ok {
							reach(fv)
						}
					}
				}
				switch v := instr.(type) {
				case *ssa.Call:
					g.recordCall(v, v.Common(), "call", fn)
					reach(v.Common().StaticCallee())
				case *ssa.Go:
					g.recordCall(v, v.Common(), "go", fn)
					reach(v.Common().StaticCallee())
				case *ssa.Defer:
					g.recordCall(v, v.Common(), "defer", fn)
					reach(v.Common().StaticCallee())
				case *ssa.MakeClosure:
					if cf, ok := v.Fn.(*ssa.Function); ok {
						g.closures[cf] = append(g.closures[cf], v)
						reach(cf)
					}
				}
			}
		}
	}
	analysed := map[string]bool{}
	for _, fn := range g.Functions {
		analysed[pkgOf(fn)] = true
	}
	scopeRes.Analysed = len(g.Functions)
	scopeRes.Finish(analysed)
	p.ScopeResult = scopeRes
	sort.Slice(g.Functions, func(i, j int) bool {
		if g.Functions[i].Pkg == g.Functions[j].Pkg {
			return g.Functions[i].String() < g.Functions[j].String()
		}
		pi, pj := pkgOf(g.Functions[i]), pkgOf(g.Functions[j])
		if pi != pj {
			return pi < pj
		}
		return g.Functions[i].String() < g.Functions[j].String()
	})
	return g
}

func pkgOf(fn *ssa.Function) string {
	// Generic instantiations have no Pkg of their own; their package
	// is the origin function's package.
	for ; fn != nil; fn = fn.Origin() {
		if fn.Pkg != nil && fn.Pkg.Pkg != nil {
			return fn.Pkg.Pkg.Path()
		}
	}
	return ""
}

func (g *Graph) inScope(fn *ssa.Function) bool {
	if fn == nil {
		return false
	}
	pp := pkgOf(fn)
	if pp == "" {
		return false
	}
	for _, rp := range g.Prog.Roots {
		if rp.Pkg != nil && rp.Pkg.Path() == pp {
			return true
		}
	}
	if g.ModulePath != "" && (pp == g.ModulePath || strings.HasPrefix(pp, g.ModulePath+"/")) {
		return true
	}
	return g.Prog.Scope.Allows(g.Prog.OriginOf(pp))
}

func (g *Graph) recordCall(instr ssa.Instruction, c *ssa.CallCommon, kind string, caller *ssa.Function) {
	callee := c.StaticCallee()
	if callee != nil {
		g.CallSites[callee] = append(g.CallSites[callee], CallSiteRef{Instr: instr, Common: c, Kind: kind, Caller: caller})
	}
}

// FuncOf returns the function containing instr in scope, or nil.
func (g *Graph) FuncOf(instr ssa.Instruction) *ssa.Function { return g.funcOf[instr] }

// Position renders an instruction position.
func (g *Graph) Position(instr ssa.Instruction) string {
	if instr == nil || instr.Pos() == 0 || g.Prog.SSA == nil || g.Prog.SSA.Fset == nil {
		return ""
	}
	return g.Prog.SSA.Fset.Position(instr.Pos()).String()
}

// ValuePosition renders a value position.
func (g *Graph) ValuePosition(v ssa.Value) string {
	if v == nil || v.Pos() == 0 || g.Prog.SSA == nil || g.Prog.SSA.Fset == nil {
		return ""
	}
	return g.Prog.SSA.Fset.Position(v.Pos()).String()
}

// AllocSites lists every allocation site in scope, in deterministic order.
func (g *Graph) AllocSites() []*AllocSite {
	var sites []*AllocSite
	for _, fn := range g.Functions {
		sites = append(sites, g.AllocSitesIn(fn)...)
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].ID < sites[j].ID })
	return sites
}

// AllocSitesIn lists allocation sites in one function.
func (g *Graph) AllocSitesIn(fn *ssa.Function) []*AllocSite {
	var sites []*AllocSite
	n := 0
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			var kind, object string
			var val ssa.Value
			switch a := instr.(type) {
			case *ssa.MakeSlice:
				kind, object, val = "make_slice", "slice backing store", a
			case *ssa.Alloc:
				kind, object, val = "alloc", "heap object ("+a.Type().String()+")", a
			case *ssa.MakeMap:
				kind, object, val = "make_map", "map backing store", a
			case *ssa.MakeChan:
				kind, object, val = "make_chan", "channel buffer", a
			default:
				continue
			}
			n++
			var pos token.Position
			if g.Prog != nil && g.Prog.SSA != nil && g.Prog.SSA.Fset != nil {
				pos = g.Prog.SSA.Fset.Position(instr.Pos())
			}
			key := allocid.FromTokenPosition(pos, pkgOf(fn), fn.String(), kind, n)
			sites = append(sites, &AllocSite{
				ID:       key.String(),
				Key:      key,
				Kind:     kind,
				Object:   object,
				Value:    val,
				InLoop:   blockInLoop(b),
				Instr:    instr,
				Function: fn,
				Position: g.Position(instr),

				ProfileLine: g.variadicLine(instr, pos),
			})
		}
	}
	return sites
}

// BlockInLoop reports whether b can reach itself (a back edge into b).
func BlockInLoop(b *ssa.BasicBlock) bool { return blockInLoop(b) }

// blockInLoop reports whether b can reach itself (a back edge into b).
func blockInLoop(b *ssa.BasicBlock) bool {
	if b == nil {
		return false
	}
	seen := map[*ssa.BasicBlock]bool{}
	stack := append([]*ssa.BasicBlock{}, b.Succs...)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == b {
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

// TypeHasPointer reports whether a value of type t can reference heap
// storage (directly or through fields/elements). Function values count:
// a closure references its environment.
func TypeHasPointer(t gotypes.Type) bool {
	return typeHasPointer(t, map[gotypes.Type]bool{})
}

func typeHasPointer(t gotypes.Type, seen map[gotypes.Type]bool) bool {
	if t == nil {
		return false
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.(type) {
	case *gotypes.Basic:
		return u.Kind() == gotypes.UnsafePointer
	case *gotypes.Pointer, *gotypes.Slice, *gotypes.Map, *gotypes.Chan, *gotypes.Signature, *gotypes.Interface:
		return true
	case *gotypes.Named:
		return typeHasPointer(u.Underlying(), seen)
	case *gotypes.Alias:
		return typeHasPointer(u.Underlying(), seen)
	case *gotypes.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if typeHasPointer(u.Field(i).Type(), seen) {
				return true
			}
		}
	case *gotypes.Array:
		return typeHasPointer(u.Elem(), seen)
	case *gotypes.Tuple:
		for i := 0; i < u.Len(); i++ {
			if typeHasPointer(u.At(i).Type(), seen) {
				return true
			}
		}
	case *gotypes.Union:
		for i := 0; i < u.Len(); i++ {
			if typeHasPointer(u.Term(i).Type(), seen) {
				return true
			}
		}
	}
	return false
}

// DescribeValue renders a short human label for a value, favoring SSA's
// own rendering ("parameter p : []byte", "build(n)", "*t0").
func DescribeValue(v ssa.Value) string {
	if v == nil {
		return "?"
	}
	s := v.String()
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// RootOfAddr walks IndexAddr/FieldAddr chains to the base value.
func RootOfAddr(v ssa.Value) ssa.Value {
	for {
		switch a := v.(type) {
		case *ssa.IndexAddr:
			v = a.X
		case *ssa.FieldAddr:
			v = a.X
		default:
			return v
		}
	}
}

// ResultValue returns the SSA value carrying result idx of a call, or nil.
func (g *Graph) ResultValue(instr ssa.Instruction, idx int) ssa.Value {
	callVal, ok := instr.(ssa.Value)
	if !ok {
		return nil
	}
	if _, isTuple := callVal.Type().Underlying().(*gotypes.Tuple); isTuple {
		for _, u := range g.Uses[callVal] {
			if ex, ok := u.Instr.(*ssa.Extract); ok && ex.Index == idx {
				return ex
			}
		}
		return nil
	}
	if idx == 0 {
		return callVal
	}
	return nil
}

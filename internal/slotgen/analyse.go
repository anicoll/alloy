package slotgen

import (
	"fmt"
	"go/token"
	gotypes "go/types"
	"sort"

	"golang.org/x/tools/go/ssa"

	shared "github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// Analyse reports the slot stores of every container in application scope.
// It builds a shared analysis context; callers running several analyses
// over one load should use AnalyseWith.
func Analyse(prog *load.Program, version string) *Report {
	return AnalyseWith(shared.Build(prog), version)
}

// AnalyseWith is Analyse over an existing shared context.
func AnalyseWith(ctx *shared.Context, version string) *Report {
	a := &analysis{g: ctx.Graph, sums: ctx.Summaries, roots: map[string]*rootInfo{}}
	a.fns = a.reachableFunctions()
	a.spawned()
	for _, fn := range a.fns {
		if fn.Blocks != nil {
			a.scan(fn)
		}
	}
	a.copies()
	a.reflectReach()
	rep := a.report(version)
	return rep
}

type rootInfo struct {
	Root
	elem    gotypes.Type
	owner   gotypes.Type // the struct type that holds the container, if any
	ctype   gotypes.Type // the container's own type (array, slice or map)
	stores  []*storeInfo
	readers []*readerInfo
	capSeen bool
}

type storeInfo struct {
	fn    *ssa.Function
	ins   ssa.Instruction
	root  *rootInfo
	op    string
	value string
	facts map[string]bool
	block []Blocker
	loadV ssa.Value // the stored value, when op is replace
}

type readerInfo struct {
	Reader
	fn  *ssa.Function
	val ssa.Value
	ins ssa.Instruction
	// later are the touching uses, for the surviving-reader test.
	touches []ssa.Instruction
}

type analysis struct {
	g     *flow.Graph
	sums  effects.Summaries
	roots map[string]*rootInfo
	// concurrent is the set of functions reachable from a go statement.
	concurrent        map[*ssa.Function]bool
	concurrentUnknown bool
	locked            map[*ssa.Function]bool
	callees           map[*ssa.Function][]*ssa.Function
	// fns are the functions scanned: the flow graph's, plus functions only
	// reachable through function values (method values, callbacks), which
	// the graph does not follow.
	fns []*ssa.Function
}

// reachableFunctions extends the flow graph's functions with the same-package
// functions reached through function values and the bodies of wrappers
// ($bound, $thunk), so readers started via wg.Go(c.Loop) are scanned.
func (a *analysis) reachableFunctions() []*ssa.Function {
	fns := append([]*ssa.Function(nil), a.g.Functions...)
	known := map[*ssa.Function]bool{}
	pkgs := map[*ssa.Package]bool{}
	for _, fn := range fns {
		known[fn] = true
		if fn.Pkg != nil {
			pkgs[fn.Pkg] = true
		}
	}
	var visit func(f *ssa.Function)
	add := func(f *ssa.Function) {
		if f == nil || known[f] || f.Blocks == nil {
			return
		}
		if f.Synthetic == "" && (f.Pkg == nil || !pkgs[f.Pkg]) {
			return
		}
		if f.TypeParams() != nil && f.Origin() == nil {
			return
		}
		known[f] = true
		fns = append(fns, f)
		visit(f)
	}
	visit = func(f *ssa.Function) {
		for _, anon := range f.AnonFuncs {
			add(anon)
		}
		for _, b := range f.Blocks {
			for _, ins := range b.Instrs {
				if cc, ok := ins.(ssa.CallInstruction); ok {
					add(cc.Common().StaticCallee())
				}
				for _, op := range ins.Operands(nil) {
					if *op != nil {
						add(funcValue(*op))
					}
				}
			}
		}
	}
	for _, fn := range a.g.Functions {
		visit(fn)
	}
	return fns
}

// spawned finds the functions that can run on another goroutine.
func (a *analysis) spawned() {
	a.concurrent = map[*ssa.Function]bool{}
	a.locked = map[*ssa.Function]bool{}
	callees := map[*ssa.Function][]*ssa.Function{}
	var seeds []*ssa.Function
	a.callees = callees
	inScope := map[*ssa.Function]bool{}
	for _, fn := range a.fns {
		inScope[fn] = true
	}
	for _, fn := range a.fns {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				// A function value (closure, bound method value or plain
				// function) that flows anywhere but a synchronous call may run
				// concurrently: wg.Go, time.AfterFunc, errgroup, a callback
				// stored, sent or forwarded to a helper that hands it on. Fail
				// closed and treat it as spawned. The one accepted flow is an
				// argument of an analysed static callee whose parameter is
				// only ever called directly.
				switch x := ins.(type) {
				case *ssa.DebugRef:
				case *ssa.MakeClosure:
					for _, bv := range x.Bindings {
						if f := funcValue(bv); f != nil {
							seeds = append(seeds, f)
						}
					}
				case ssa.CallInstruction:
					com := x.Common()
					var sc *ssa.Function
					if _, isGo := ins.(*ssa.Go); !isGo {
						if c := com.StaticCallee(); c != nil && inScope[c] && c.Blocks != nil {
							sc = c
						}
					}
					for i, arg := range com.Args {
						f := funcValue(arg)
						if f == nil {
							continue
						}
						if sc != nil && len(sc.Params) == len(com.Args) && onlyCalled(sc.Params[i]) {
							continue
						}
						seeds = append(seeds, f)
					}
				default:
					for _, op := range ins.Operands(nil) {
						if *op != nil {
							if f := funcValue(*op); f != nil {
								seeds = append(seeds, f)
							}
						}
					}
				}
				cc, ok := ins.(ssa.CallInstruction)
				if !ok {
					continue
				}
				callee := cc.Common().StaticCallee()
				if callee != nil {
					switch callee.String() {
					case "(*sync.Mutex).Lock", "(*sync.RWMutex).Lock", "(*sync.RWMutex).RLock":
						a.locked[fn] = true
					}
				}
				if _, isGo := ins.(*ssa.Go); isGo {
					if callee == nil {
						a.concurrentUnknown = true
						continue
					}
					seeds = append(seeds, callee)
				}
				if callee != nil {
					callees[fn] = append(callees[fn], callee)
				}
				// Closures created here run wherever they are called.
				for _, op := range ins.Operands(nil) {
					if mc, ok := (*op).(*ssa.MakeClosure); ok {
						if f, ok := mc.Fn.(*ssa.Function); ok {
							callees[fn] = append(callees[fn], f)
						}
					}
				}
			}
		}
	}
	var walk func(f *ssa.Function)
	walk = func(f *ssa.Function) {
		if a.concurrent[f] {
			return
		}
		a.concurrent[f] = true
		cs, known := callees[f]
		if !known && f.Blocks != nil {
			// Synthetic wrappers ($bound, $thunk) are not in the graph;
			// scan their bodies for what they call.
			for _, b := range f.Blocks {
				for _, ins := range b.Instrs {
					if cc, ok := ins.(ssa.CallInstruction); ok {
						if c := cc.Common().StaticCallee(); c != nil {
							cs = append(cs, c)
						}
					}
					for _, op := range ins.Operands(nil) {
						if v := *op; v != nil {
							if mc, ok := v.(*ssa.MakeClosure); ok {
								if cf, ok := mc.Fn.(*ssa.Function); ok {
									cs = append(cs, cf)
								}
							}
						}
					}
				}
			}
		}
		for _, c := range cs {
			walk(c)
		}
		for _, anon := range f.AnonFuncs {
			walk(anon)
		}
	}
	for _, s := range seeds {
		walk(s)
	}
}

// funcValue returns the function behind a closure or function value.
func funcValue(v ssa.Value) *ssa.Function {
	switch x := v.(type) {
	case *ssa.MakeClosure:
		f, _ := x.Fn.(*ssa.Function)
		return f
	case *ssa.Function:
		return x
	}
	return nil
}

// onlyCalled reports whether every use of a function-typed parameter is a
// synchronous call of it.
func onlyCalled(p *ssa.Parameter) bool {
	refs := p.Referrers()
	if refs == nil {
		return true
	}
	for _, r := range *refs {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.Call:
			if x.Call.Value != ssa.Value(p) || containsValue(x.Call.Args, p) {
				return false
			}
		case *ssa.Defer:
			if x.Call.Value != ssa.Value(p) || containsValue(x.Call.Args, p) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func containsValue(vs []ssa.Value, v ssa.Value) bool {
	for _, x := range vs {
		if x == v {
			return true
		}
	}
	return false
}

func fieldKey(fa *ssa.FieldAddr) (string, gotypes.Type) {
	pt, ok := fa.X.Type().Underlying().(*gotypes.Pointer)
	if !ok {
		return "", nil
	}
	st, ok := pt.Elem().Underlying().(*gotypes.Struct)
	if !ok || fa.Field >= st.NumFields() {
		return "", nil
	}
	return gotypes.TypeString(pt.Elem(), func(p *gotypes.Package) string { return p.Path() }) + "." + st.Field(fa.Field).Name(), pt.Elem()
}

// container identifies the slots a store or load addresses. It returns the
// container address (a FieldAddr or Global) so callers can inspect how the
// container itself is used.
func (a *analysis) container(v any) (*rootInfo, ssa.Value) {
	var base ssa.Value
	var kind string
	var slots int64
	var elem gotypes.Type
	switch x := v.(type) {
	case *ssa.IndexAddr:
		switch t := x.X.Type().Underlying().(type) {
		case *gotypes.Pointer:
			arr, ok := t.Elem().Underlying().(*gotypes.Array)
			if !ok {
				return nil, nil
			}
			kind, slots, elem = FixedArray, arr.Len(), arr.Elem()
			base = x.X
		case *gotypes.Slice:
			kind, elem = SliceSlots, t.Elem()
			if ld, ok := x.X.(*ssa.UnOp); ok && ld.Op == token.MUL {
				base = ld.X
			} else {
				base = x.X
			}
		default:
			return nil, nil
		}
	case *ssa.Lookup:
		m, ok := x.X.Type().Underlying().(*gotypes.Map)
		if !ok {
			return nil, nil
		}
		kind, elem = MapSlots, m.Elem()
		if ld, ok := x.X.(*ssa.UnOp); ok && ld.Op == token.MUL {
			base = ld.X
		} else {
			base = x.X
		}
	case *ssa.MapUpdate:
		m, ok := x.Map.Type().Underlying().(*gotypes.Map)
		if !ok {
			return nil, nil
		}
		kind, elem = MapSlots, m.Elem()
		if ld, ok := x.Map.(*ssa.UnOp); ok && ld.Op == token.MUL {
			base = ld.X
		} else {
			base = x.Map
		}
	default:
		return nil, nil
	}
	if _, ok := elem.Underlying().(*gotypes.Slice); !ok {
		return nil, nil
	}
	var key string
	var owner gotypes.Type
	switch b := base.(type) {
	case *ssa.FieldAddr:
		key, owner = fieldKey(b)
	case *ssa.Global:
		key = b.Pkg.Pkg.Path() + "." + b.Name()
	default:
		// Locals and parameters are not persistent ownership roots.
		return nil, nil
	}
	if key == "" {
		return nil, nil
	}
	r := a.roots[key]
	if r == nil {
		var ctype gotypes.Type
		if pt, ok := base.Type().Underlying().(*gotypes.Pointer); ok {
			ctype = pt.Elem()
		}
		r = &rootInfo{Root: Root{ID: key, Kind: kind, Slots: slots, Element: elem.String()}, elem: elem, owner: owner, ctype: ctype}
		a.roots[key] = r
	}
	return r, base
}

func (a *analysis) scan(fn *ssa.Function) {
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			switch x := ins.(type) {
			case *ssa.Store:
				if ia, ok := x.Addr.(*ssa.IndexAddr); ok {
					if r, _ := a.container(ia); r != nil {
						a.store(fn, ins, r, x.Val)
					}
				}
			case *ssa.MapUpdate:
				if r, _ := a.container(x); r != nil {
					a.store(fn, ins, r, x.Value)
				}
			case *ssa.UnOp:
				if x.Op != token.MUL {
					continue
				}
				if ia, ok := x.X.(*ssa.IndexAddr); ok {
					if r, _ := a.container(ia); r != nil {
						a.reader(fn, ins, r, x)
					}
				}
			case *ssa.Lookup:
				if r, _ := a.container(x); r != nil {
					a.reader(fn, ins, r, x)
				}
			case *ssa.Call:
				if bn := builtinName(&x.Call); bn == "delete" && len(x.Call.Args) == 2 {
					if ld, ok := x.Call.Args[0].(*ssa.UnOp); ok {
						// Identify the map through a lookup-shaped probe.
						if r := a.mapRoot(ld); r != nil {
							s := &storeInfo{fn: fn, ins: ins, root: r, op: "delete", value: "none", facts: map[string]bool{EvictionOnly: true}}
							r.stores = append(r.stores, s)
						}
					}
				}
			}
		}
	}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			if fa, ok := ins.(*ssa.FieldAddr); ok {
				a.containerUse(fa)
			}
		}
	}
}

func (a *analysis) mapRoot(ld *ssa.UnOp) *rootInfo {
	fa, ok := ld.X.(*ssa.FieldAddr)
	if !ok {
		return nil
	}
	m, ok := ld.Type().Underlying().(*gotypes.Map)
	if !ok {
		return nil
	}
	if _, ok := m.Elem().Underlying().(*gotypes.Slice); !ok {
		return nil
	}
	key, owner := fieldKey(fa)
	if key == "" {
		return nil
	}
	r := a.roots[key]
	if r == nil {
		r = &rootInfo{Root: Root{ID: key, Kind: MapSlots, Element: m.Elem().String()}, elem: m.Elem(), owner: owner}
		a.roots[key] = r
	}
	return r
}

// containerUse flags uses of a container that let its slot headers reach
// code this analysis does not see.
func (a *analysis) containerUse(fa *ssa.FieldAddr) {
	key, owner := fieldKey(fa)
	if key == "" {
		return
	}
	ft := fa.Type().Underlying().(*gotypes.Pointer).Elem()
	var okType bool
	switch t := ft.Underlying().(type) {
	case *gotypes.Array:
		_, okType = t.Elem().Underlying().(*gotypes.Slice)
	case *gotypes.Slice:
		_, okType = t.Elem().Underlying().(*gotypes.Slice)
	case *gotypes.Map:
		_, okType = t.Elem().Underlying().(*gotypes.Slice)
	}
	if !okType {
		return
	}
	r := a.roots[key]
	if r == nil {
		r = &rootInfo{Root: Root{ID: key, Element: ft.String()}, owner: owner, ctype: ft}
		switch t := ft.Underlying().(type) {
		case *gotypes.Array:
			r.Kind, r.Slots, r.elem = FixedArray, t.Len(), t.Elem()
		case *gotypes.Slice:
			r.Kind, r.elem = SliceSlots, t.Elem()
		case *gotypes.Map:
			r.Kind, r.elem = MapSlots, t.Elem()
		}
		a.roots[key] = r
	}
	for _, ref := range *fa.Referrers() {
		switch x := ref.(type) {
		case *ssa.DebugRef, *ssa.IndexAddr:
		case *ssa.Store:
			// &c.slots kept elsewhere reaches every slot later.
			if x.Val == ssa.Value(fa) {
				r.Escapes = true
				r.note(a.g.Position(x), "the container's address is stored")
			}
			// c.slots = fresh container: the old container leaves with
			// its entries; not an escape of the slots. A container filled
			// from anything but a zero value holds storage owned elsewhere.
			if x.Addr == ssa.Value(fa) {
				if _, zero := x.Val.(*ssa.Const); !zero {
					r.Foreign = true
					r.note(a.g.Position(x), "the whole container is assigned from another value")
				}
			}
		case *ssa.UnOp:
			if x.Op != token.MUL {
				r.Escapes = true
				r.note(a.g.Position(x), fmt.Sprintf("used by %T", x))
				continue
			}
			if _, isArr := ft.Underlying().(*gotypes.Array); isArr {
				// A loaded array that nothing uses (the range expression of
				// `for i := range c.slots`) copies no slot headers anywhere.
				live := false
				for _, lr := range *x.Referrers() {
					switch y := lr.(type) {
					case *ssa.DebugRef:
					case *ssa.Call:
						if builtinName(&y.Call) != "len" {
							live = true
						}
					default:
						live = true
					}
				}
				if live {
					r.Copied = true
					r.note(a.g.Position(x), "the array value is loaded and used (copied)")
				}
				continue
			}
			for _, lr := range *x.Referrers() {
				switch y := lr.(type) {
				case *ssa.DebugRef, *ssa.IndexAddr, *ssa.Lookup, *ssa.Range:
				case *ssa.MapUpdate:
					// Updating this container is fine; putting it into a
					// map, as key or value, lets it out.
					if y.Key == ssa.Value(x) || y.Value == ssa.Value(x) {
						r.Escapes = true
						r.note(a.g.Position(y), "the container is stored into a map")
					}
				case *ssa.Call:
					switch builtinName(&y.Call) {
					case "len", "delete", "cap":
					default:
						r.Escapes = true
						r.note(a.g.Position(y), "passed to builtin "+builtinName(&y.Call))
					}
				default:
					r.Escapes = true
					r.note(a.g.Position(y.(ssa.Instruction)), fmt.Sprintf("used by %T", y))
				}
			}
		default:
			r.Escapes = true
			r.note(a.g.Position(ref), fmt.Sprintf("used by %T", ref))
		}
	}
}

func (r *rootInfo) note(pos, what string) {
	if r.Evidence == "" {
		r.Evidence = pos + ": " + what
	}
}

// copies marks containers whose enclosing struct is loaded by value: the
// copy holds the same slot headers.
func (a *analysis) copies() {
	byOwner := map[string][]*rootInfo{}
	for _, r := range a.roots {
		if r.owner != nil {
			byOwner[r.owner.String()] = append(byOwner[r.owner.String()], r)
		}
	}
	if len(byOwner) == 0 {
		return
	}
	for _, fn := range a.fns {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				u, ok := ins.(*ssa.UnOp)
				if !ok || u.Op != token.MUL {
					continue
				}
				if al, ok := u.X.(*ssa.Alloc); ok && al.Comment == "complit" {
					continue // a composite literal being assigned: nothing else holds its headers yet
				}
				for _, r := range byOwner[u.Type().String()] {
					r.Copied = true
					r.note(a.g.Position(u), "the enclosing struct is loaded by value")
				}
			}
		}
	}
}

// reflectReach marks containers that reach reflect or unsafe: a value whose
// type holds the container (the container, its struct, or anything that
// contains either) converted to an interface or to unsafe.Pointer can be
// read or aliased through reflect, fmt or raw memory, none of which the
// reader analysis models.
func (a *analysis) reflectReach() {
	if len(a.roots) == 0 {
		return
	}
	for _, fn := range a.fns {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				var t gotypes.Type
				what := ""
				switch x := ins.(type) {
				case *ssa.MakeInterface:
					if onlyKeepAlive(x) {
						continue // runtime.KeepAlive does not read its argument
					}
					t, what = x.X.Type(), "converted to an interface (reflect or fmt may read it)"
				case *ssa.Convert:
					if bt, ok := x.Type().Underlying().(*gotypes.Basic); ok && bt.Kind() == gotypes.UnsafePointer {
						t, what = x.X.Type(), "converted to unsafe.Pointer"
					}
				}
				if t == nil {
					continue
				}
				for _, r := range a.roots {
					if r.Reflect {
						continue
					}
					// A pointer to one slot (&c.slots[i]) reaches the same
					// memory through unsafe or reflect.
					slotPtr := r.elem != nil && gotypes.Identical(t, gotypes.NewPointer(r.elem))
					if slotPtr || typeHolds(t, r.owner, map[gotypes.Type]bool{}) || typeHolds(t, r.ctype, map[gotypes.Type]bool{}) {
						r.Reflect = true
						r.note(a.g.Position(ins), what)
					}
				}
			}
		}
	}
}

// onlyKeepAlive reports whether the interface value is used only as the
// argument of runtime.KeepAlive, which never reads it.
func onlyKeepAlive(mi *ssa.MakeInterface) bool {
	refs := mi.Referrers()
	if refs == nil || len(*refs) == 0 {
		return false
	}
	for _, r := range *refs {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		c, ok := r.(*ssa.Call)
		if !ok {
			return false
		}
		if f := c.Call.StaticCallee(); f == nil || f.String() != "runtime.KeepAlive" {
			return false
		}
	}
	return true
}

// typeHolds reports whether a value of type t contains or points to a value
// of type target.
func typeHolds(t, target gotypes.Type, seen map[gotypes.Type]bool) bool {
	if t == nil || target == nil || seen[t] {
		return false
	}
	seen[t] = true
	if gotypes.Identical(t, target) {
		return true
	}
	switch u := t.Underlying().(type) {
	case *gotypes.Pointer:
		return typeHolds(u.Elem(), target, seen)
	case *gotypes.Slice:
		return typeHolds(u.Elem(), target, seen)
	case *gotypes.Array:
		return typeHolds(u.Elem(), target, seen)
	case *gotypes.Map:
		return typeHolds(u.Key(), target, seen) || typeHolds(u.Elem(), target, seen)
	case *gotypes.Chan:
		return typeHolds(u.Elem(), target, seen)
	case *gotypes.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if typeHolds(u.Field(i).Type(), target, seen) {
				return true
			}
		}
	}
	return false
}

// reaches reports whether calling from may execute target, directly or
// through static calls and closures.
func (a *analysis) reaches(from, target *ssa.Function) bool {
	seen := map[*ssa.Function]bool{}
	var walk func(f *ssa.Function) bool
	walk = func(f *ssa.Function) bool {
		if f == target {
			return true
		}
		if seen[f] {
			return false
		}
		seen[f] = true
		for _, c := range a.callees[f] {
			if walk(c) {
				return true
			}
		}
		for _, anon := range f.AnonFuncs {
			if walk(anon) {
				return true
			}
		}
		return false
	}
	return walk(from)
}

func builtinName(c *ssa.CallCommon) string {
	if b, ok := c.Value.(*ssa.Builtin); ok {
		return b.Name()
	}
	return ""
}

// Use kinds of one reference to a slice value.
const (
	uTouch   = "touch"
	uLen     = "len"
	uCap     = "cap"
	uDerive  = "derive"
	uReturn  = "return"
	uRetain  = "retain"
	uPublish = "publish"
	uUnknown = "unknown"
)

type use struct {
	kind    string
	ins     ssa.Instruction
	derived ssa.Value
	why     string
}

func (a *analysis) classify(val ssa.Value, ref ssa.Instruction) use {
	switch r := ref.(type) {
	case *ssa.DebugRef:
		return use{kind: "ignore", ins: ref}
	case *ssa.Call:
		switch builtinName(&r.Call) {
		case "len":
			return use{kind: uLen, ins: ref}
		case "cap":
			return use{kind: uCap, ins: ref}
		case "copy":
			return use{kind: uTouch, ins: ref, why: "copy"}
		case "append":
			if len(r.Call.Args) == 2 && r.Call.Args[0] == val {
				return use{kind: uRetain, ins: ref, why: "appended to, result may share the storage"}
			}
			return use{kind: uTouch, ins: ref, why: "append source"}
		case "":
		default:
			return use{kind: uUnknown, ins: ref, why: "builtin " + builtinName(&r.Call)}
		}
		callee := r.Call.StaticCallee()
		sum := a.sums[callee]
		if callee == nil || sum == nil || !sum.Known || len(sum.RelyingOn) > 0 {
			return use{kind: uUnknown, ins: ref, why: "passed to a call with no known summary"}
		}
		for i, arg := range r.Call.Args {
			if arg != val {
				continue
			}
			if i >= len(sum.Params) {
				return use{kind: uUnknown, ins: ref, why: "argument beyond the summarised parameters"}
			}
			p := sum.Params[i]
			switch {
			case p.Returned:
				return use{kind: uReturn, ins: ref, why: "callee " + callee.Name() + " returns the argument"}
			case p.Spawned || p.SentReference || p.PanicExit:
				return use{kind: uPublish, ins: ref, why: "callee " + callee.Name() + " publishes the argument"}
			case p.Retained || p.Captured:
				return use{kind: uRetain, ins: ref, why: "callee " + callee.Name() + " retains the argument"}
			}
			for _, srcs := range sum.ReturnsFromParam {
				for _, s := range srcs {
					if s == i {
						return use{kind: uReturn, ins: ref, why: "callee returns the argument"}
					}
				}
			}
		}
		return use{kind: uTouch, ins: ref, why: "non-retaining call to " + callee.Name()}
	case *ssa.Slice:
		return use{kind: uDerive, ins: ref, derived: r}
	case *ssa.BinOp:
		// Comparing a slot value with nil reads only the header.
		if r.Op == token.EQL || r.Op == token.NEQ {
			if c, ok := r.X.(*ssa.Const); ok && c.IsNil() {
				return use{kind: uLen, ins: ref}
			}
			if c, ok := r.Y.(*ssa.Const); ok && c.IsNil() {
				return use{kind: uLen, ins: ref}
			}
		}
		return use{kind: uUnknown, ins: ref, why: "comparison"}
	case *ssa.IndexAddr:
		for _, rr := range *r.Referrers() {
			switch x := rr.(type) {
			case *ssa.UnOp:
				if x.Op == token.MUL {
					continue
				}
			case *ssa.Store:
				if x.Addr == ssa.Value(r) {
					continue
				}
			case *ssa.DebugRef:
				continue
			}
			return use{kind: uRetain, ins: ref, why: "interior pointer"}
		}
		return use{kind: uTouch, ins: ref, why: "element access"}
	case *ssa.Convert:
		if basic, ok := r.Type().Underlying().(*gotypes.Basic); ok && basic.Kind() == gotypes.String {
			return use{kind: uTouch, ins: ref, why: "string conversion copies"}
		}
		return use{kind: uRetain, ins: ref, why: "conversion may alias the storage"}
	case *ssa.Return:
		return use{kind: uReturn, ins: ref, why: "returned"}
	case *ssa.Store, *ssa.MapUpdate:
		return use{kind: uRetain, ins: ref, why: "stored"}
	case *ssa.MakeClosure:
		return use{kind: uRetain, ins: ref, why: "captured by a closure"}
	case *ssa.MakeInterface:
		return use{kind: uPublish, ins: ref, why: "converted to an interface"}
	case *ssa.Send, *ssa.Go, *ssa.Defer, *ssa.Panic:
		return use{kind: uPublish, ins: ref, why: fmt.Sprintf("%T", ref)}
	case *ssa.Phi:
		return use{kind: uUnknown, ins: ref, why: "merged with another value"}
	}
	return use{kind: uUnknown, ins: ref, why: fmt.Sprintf("unmodelled %T", ref)}
}

// uses collects the classified uses of root and every header derived from
// it, skipping the instructions in skip.
func (a *analysis) uses(root ssa.Value, skip map[ssa.Instruction]bool) []use {
	var out []use
	seen := map[ssa.Value]bool{}
	var walk func(v ssa.Value)
	walk = func(v ssa.Value) {
		if seen[v] {
			return
		}
		seen[v] = true
		refs := v.Referrers()
		if refs == nil {
			return
		}
		for _, ref := range *refs {
			if skip[ref] {
				continue
			}
			u := a.classify(v, ref)
			if u.kind == "ignore" {
				continue
			}
			out = append(out, u)
			if u.kind == uDerive {
				walk(u.derived)
			}
		}
	}
	walk(root)
	return out
}

func (a *analysis) reader(fn *ssa.Function, ins ssa.Instruction, r *rootInfo, val ssa.Value) {
	rd := &readerInfo{fn: fn, val: val, ins: ins}
	rd.Function = fn.String()
	rd.Position = a.g.Position(ins)
	rd.Locked = a.locked[fn]
	rd.Concurrent = a.concurrent[fn] || a.concurrentUnknown
	rd.Kind = ReadOnly
	rank := map[string]int{ReadOnly: 0, ReturnedAlias: 3, Retained: 2, Published: 4, UnknownLife: 1}
	for _, u := range a.uses(val, nil) {
		k := ""
		switch u.kind {
		case uTouch, uLen, uDerive:
			if u.kind != uDerive {
				rd.touches = append(rd.touches, u.ins)
			}
			continue
		case uCap:
			r.capSeen = true
			rd.touches = append(rd.touches, u.ins)
			continue
		case uReturn:
			k = ReturnedAlias
		case uRetain:
			k = Retained
		case uPublish:
			k = Published
		default:
			k = UnknownLife
		}
		if rank[k] > rank[rd.Kind] {
			rd.Kind, rd.Detail = k, u.why
		}
	}
	r.readers = append(r.readers, rd)
}

func (a *analysis) store(fn *ssa.Function, ins ssa.Instruction, r *rootInfo, val ssa.Value) {
	s := &storeInfo{fn: fn, ins: ins, root: r, op: "replace", facts: map[string]bool{}, loadV: val}
	r.stores = append(r.stores, s)
	if c, ok := val.(*ssa.Const); ok && c.IsNil() {
		s.op, s.value = "evict", "nil"
		s.facts[EvictionOnly] = true
		return
	}
	base := val
	for {
		sl, ok := base.(*ssa.Slice)
		if !ok {
			break
		}
		base = sl.X
	}
	skip := map[ssa.Instruction]bool{ins: true}
	switch b := base.(type) {
	case *ssa.MakeSlice:
		s.value = a.fresh(s, b, val, skip)
	case *ssa.Call:
		if builtinName(&b.Call) == "append" && len(b.Call.Args) == 2 {
			if c, ok := b.Call.Args[0].(*ssa.Const); ok && c.IsNil() {
				s.facts[FullyOverwritten] = true
				s.value = a.fresh(s, b, val, skip)
				return
			}
		}
		s.value = UnknownVal
	case *ssa.Parameter, *ssa.FreeVar:
		s.value = Borrowed
	default:
		s.value = UnknownVal
	}
}

// fresh decides whether the stored fresh allocation stays exclusively owned
// by the slot after the store.
func (a *analysis) fresh(s *storeInfo, root ssa.Value, stored ssa.Value, skip map[ssa.Instruction]bool) string {
	state := OwnedFresh
	for _, u := range a.uses(root, skip) {
		switch u.kind {
		case uTouch, uLen:
		case uCap:
			s.facts[CapObservable] = true
		default:
			state = Aliased
			s.facts[ValueAliased] = true
		}
	}
	if mk, ok := root.(*ssa.MakeSlice); ok {
		// make(n) immediately overwritten by copy(dst, src) of len(src).
		if call, ok := mk.Len.(*ssa.Call); ok && builtinName(&call.Call) == "len" && len(call.Call.Args) == 1 {
			src := call.Call.Args[0]
			for _, u := range a.uses(root, nil) {
				if c, ok := u.ins.(*ssa.Call); ok && builtinName(&c.Call) == "copy" && len(c.Call.Args) == 2 && c.Call.Args[1] == src {
					s.facts[FullyOverwritten] = true
				}
			}
		}
	}
	return state
}

func pointerFree(t gotypes.Type) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Basic:
		return u.Kind() != gotypes.String && u.Kind() != gotypes.UnsafePointer && u.Kind() != gotypes.UntypedNil
	case *gotypes.Array:
		return pointerFree(u.Elem())
	case *gotypes.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if !pointerFree(u.Field(i).Type()) {
				return false
			}
		}
		return true
	}
	return false
}

func (a *analysis) report(version string) *Report {
	rep := &Report{SchemaVersion: SchemaVersion, Tool: version}
	keys := make([]string, 0, len(a.roots))
	for k := range a.roots {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r := a.roots[k]
		if len(r.stores) == 0 && len(r.readers) == 0 {
			continue
		}
		r.Stores = len(r.stores)
		for _, rd := range r.readers {
			r.Readers = append(r.Readers, rd.Reader)
		}
		sort.Slice(r.Readers, func(i, j int) bool { return r.Readers[i].Position < r.Readers[j].Position })
		rep.Roots = append(rep.Roots, r.Root)
		var badReaders []*readerInfo
		for _, rd := range r.readers {
			if rd.Kind != ReadOnly {
				badReaders = append(badReaders, rd)
			}
		}
		concurrentRoot := a.concurrentUnknown
		lockedRoot := false
		for _, rd := range r.readers {
			concurrentRoot = concurrentRoot || a.concurrent[rd.fn]
			lockedRoot = lockedRoot || a.locked[rd.fn]
		}
		for _, s := range r.stores {
			site := Site{ID: s.fn.String() + "@" + a.g.Position(s.ins), Root: r.ID, Function: s.fn.String(), Position: a.g.Position(s.ins), Op: s.op, Value: s.value}
			facts := map[string]bool{}
			for f := range s.facts {
				facts[f] = true
			}
			block := func(code, detail string) {
				site.Blockers = append(site.Blockers, Blocker{Strategy: SlotReuse, Code: code, Detail: detail})
			}
			if s.op == "replace" {
				switch s.value {
				case Borrowed:
					facts[ValueBorrowed] = true
					block(ValueBorrowed, "assignment alone does not establish that the cache owns the value")
				case Aliased:
					block(ValueAliased, "a reference to the stored value survives the store")
				case UnknownVal:
					facts[ValueUnknown] = true
					block(ValueUnknown, "the stored value is not a fresh allocation in this function")
				}
			} else {
				block(EvictionOnly, "no value replaces the entry, so there is no new storage to reuse")
			}
			if r.Kind != FixedArray {
				facts[UnboundedSlots] = true
				block(UnboundedSlots, r.Kind+" slots are outside the supported subset")
			}
			if r.Escapes {
				facts[ContainerEscapes] = true
				block(ContainerEscapes, "the slots are reachable by code this analysis does not follow")
			}
			// Reuse overwrites the storage a slot holds, so every store into
			// the container must put in storage owned here: one foreign or
			// unknown store taints every site of the container.
			foreign := r.Foreign
			for _, o := range r.stores {
				if o.op == "replace" && o.value != OwnedFresh {
					foreign = true
				}
			}
			if foreign {
				facts[ForeignStorage] = true
				block(ForeignStorage, "another store into this container puts in storage that is not a fresh allocation owned here")
			}
			if r.Reflect {
				facts[ReflectReach] = true
				block(ReflectReach, "the container reaches reflect or unsafe, which can read or alias slot values unseen")
			}
			if r.Copied {
				facts[ContainerCopied] = true
				block(ContainerCopied, "a copy of the container holds the same slot headers")
			}
			for _, rd := range badReaders {
				code := map[string]string{ReturnedAlias: ReaderReturns, Retained: ReaderRetains, Published: ReaderRetains, UnknownLife: ReaderUnknown}[rd.Kind]
				facts[code] = true
				block(code, fmt.Sprintf("%s at %s: %s", rd.Function, rd.Position, rd.Detail))
			}
			for _, rd := range r.readers {
				if surviving := a.survives(rd, s); surviving != "" {
					facts[SurvivingReader] = true
					block(SurvivingReader, fmt.Sprintf("the value read at %s is used after %s", rd.Position, surviving))
				}
			}
			if r.capSeen || facts[CapObservable] {
				facts[CapObservable] = true
				block(CapObservable, "capacity of a slot value is observed, so reuse could change it")
			}
			if concurrentRoot || a.concurrent[s.fn] {
				facts[ConcurrentAccess] = true
				block(ConcurrentAccess, "the store or a reader can run on another goroutine; locks do not bound a reader's lifetime")
			}
			if a.locked[s.fn] || lockedRoot {
				facts[LockProtected] = true
			}
			if r.elem != nil {
				if st, ok := r.elem.Underlying().(*gotypes.Slice); ok && !pointerFree(st.Elem()) {
					facts[PointerElements] = true
					block(PointerElements, "reuse is limited to pointer-free element types")
				}
			}
			if s.op == "replace" && len(site.Blockers) == 0 {
				site.Eligible = []Strategy{SlotReuse}
			}
			for f := range facts {
				site.Facts = append(site.Facts, f)
			}
			sort.Strings(site.Facts)
			sort.Slice(site.Blockers, func(i, j int) bool { return site.Blockers[i].Code < site.Blockers[j].Code })
			rep.Sites = append(rep.Sites, site)
		}
	}
	sort.Slice(rep.Sites, func(i, j int) bool { return rep.Sites[i].ID < rep.Sites[j].ID })
	summarise(rep)
	return rep
}

func summarise(rep *Report) {
	s := &rep.Summary
	s.Roots = len(rep.Roots)
	for _, st := range rep.Sites {
		s.Stores++
		if len(st.Eligible) > 0 {
			s.Eligible++
		}
		switch st.Value {
		case Borrowed:
			s.Borrowed++
		case Aliased:
			s.Aliased++
		}
		if st.Op == "evict" || st.Op == "delete" {
			s.Evictions++
		}
		for _, f := range st.Facts {
			if f == SurvivingReader {
				s.Surviving++
			}
		}
	}
}

// survives reports how a value read from the container can still be used
// after store s replaced it: directly, in the same function, or after a call
// that may execute the store. It returns a description, or "" if it cannot.
func (a *analysis) survives(rd *readerInfo, s *storeInfo) string {
	if rd.fn == s.fn {
		for _, t := range rd.touches {
			if afterIns(s.ins, rd.val, t) {
				return "this store"
			}
		}
	}
	for _, b := range rd.fn.Blocks {
		for _, ins := range b.Instrs {
			cc, ok := ins.(ssa.CallInstruction)
			if !ok {
				continue
			}
			callee := cc.Common().StaticCallee()
			if callee == nil || !a.reaches(callee, s.fn) {
				continue
			}
			if !afterIns(rd.ins, rd.val, ins) {
				continue // the call does not follow the read
			}
			for _, t := range rd.touches {
				if t != ins && afterIns(ins, rd.val, t) {
					return "the call to " + callee.Name() + ", which may execute this store"
				}
			}
		}
	}
	return ""
}

func reachableFrom(start, cut *ssa.BasicBlock) map[*ssa.BasicBlock]bool {
	seen := map[*ssa.BasicBlock]bool{}
	var walk func(b *ssa.BasicBlock)
	walk = func(b *ssa.BasicBlock) {
		for _, s := range b.Succs {
			if s == cut || seen[s] {
				continue
			}
			seen[s] = true
			walk(s)
		}
	}
	walk(start)
	return seen
}

func instrIndex(b *ssa.BasicBlock, ins ssa.Instruction) int {
	for i, x := range b.Instrs {
		if x == ins {
			return i
		}
	}
	return -1
}

// afterIns reports whether use can execute after store while still reading
// the definition of def that the store overwrote. A path through def's own
// block redefines it.
func afterIns(store ssa.Instruction, def ssa.Value, use ssa.Instruction) bool {
	var cut *ssa.BasicBlock
	if di, ok := def.(ssa.Instruction); ok {
		cut = di.Block()
	}
	sb, ub := store.Block(), use.Block()
	if sb == ub && instrIndex(ub, use) > instrIndex(sb, store) {
		return true
	}
	return reachableFrom(sb, cut)[ub]
}

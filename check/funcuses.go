package check

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/service"
)

// FuncUse is what one function was found to reach of the system: the services
// of the standard functions with a "Uses:" line that it can call, and how it
// reaches each one. Unknown says it may use more than Services: it reaches a
// declared extern of the user's own, or calls through a function value or an
// interface whose implementation wasn't found where the call is.
//
// A generic function that nothing instantiates has no entry, as nothing was
// worked out for it.
type FuncUse struct {
	Services []string            // in service.All order
	Via      map[string][]string // service -> the chain after this function, ending at a function of std
	Unknown  bool
}

// terminalNote returns the services a function of std or the prelude says it
// gives access to, in its "Uses:" line.
func (c *checker) terminalNote(h *hir.Func) ([]string, bool) {
	o := c.owners[h]
	if o.decl == nil || o.pkg == nil || o.pkg.kind == pkgUser {
		return nil, false
	}
	return usesNote(o.decl.Doc)
}

// externSeed reports whether h is opaque at the C boundary: a declared extern
// of a package of the program's own. The externs of std and the prelude are
// the substrate the "Uses:" lines are written against, and functions the
// compiler writes (clone, drop, eq and the like) have no declaration at all.
func (c *checker) externSeed(h *hir.Func) bool {
	if !h.Extern {
		return false
	}
	o := c.owners[h]
	return o.decl != nil && o.pkg != nil && o.pkg.kind == pkgUser
}

// ffiSeed reports whether h is a function of the ffi package, which reads
// or prepares arbitrary C memory: C reached through it can do anything, so
// its callers may use more than any "Uses:" line could say.
func (c *checker) ffiSeed(h *hir.Func) bool {
	o := c.owners[h]
	return o.decl != nil && o.pkg != nil && o.pkg.kind == pkgStd && o.pkg.path == "ffi"
}

// useEdges are the edges funcUses walks from h: what h calls, without the
// vtable methods it depended on only for boxing. Boxing alone (constructing and
// returning a value) earns no credit: nothing is called. See closeNeeds.
func (c *checker) useEdges(h *hir.Func) []*hir.Func {
	var out []*hir.Func
	for _, g := range c.deps[h] {
		if !c.boxDeps[h][g] && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

// resolvePendings records indirect calls through local func values whose
// targets are known only now that bodies are complete: a local whose sole
// definition is a Let of a FuncRef or Closure. A call that does not resolve
// to a known target seeds unknown on the caller when the local's value may
// have come from outside the function (see localInfo.external): an alias of
// a parameter, capture, field, index or match binding, an assignment from
// such a value, or a local handed to any call (a mut borrow may overwrite
// it). A local of internal origin the walk could not resolve — a call
// result whose callee the dep walk already credits, or a reassignment among
// internal values — seeds nothing and is credited through those dep edges.
// Returns the callers seeded that way.
func (c *checker) resolvePendings() map[*hir.Func]bool {
	lateRest := map[*hir.Func]bool{}
	if len(c.pend) == 0 {
		return lateRest
	}
	bodies := map[*hir.Func]map[*hir.Local]*hir.Func{}
	tainted := map[*hir.Func]map[*hir.Local]bool{}
	targets := func(h *hir.Func) map[*hir.Local]*hir.Func {
		if m, ok := bodies[h]; ok {
			return m
		}
		m := map[*hir.Local]*hir.Func{}
		t := map[*hir.Local]bool{}
		bodies[h], tainted[h] = m, t
		collectLocalFuncs(reflect.ValueOf(h.Body), m, t)
		return m
	}
	infos := map[*hir.Func]*localInfo{}
	infoOf := func(h *hir.Func) *localInfo {
		if in, ok := infos[h]; ok {
			return in
		}
		in := collectLocalInfo(h)
		infos[h] = in
		return in
	}
	for _, p := range c.pend {
		ext := infoOf(p.from).external(p.local, map[*hir.Local]bool{})
		tgt := targets(p.from)[p.local]
		if ext || (tgt == nil && p.anyParamCall) {
			lateRest[p.from] = true
			continue
		}
		if tgt == nil || tainted[p.from][p.local] {
			continue
		}
		if len(tgt.Params) != len(p.lit) {
			lateRest[p.from] = true
			continue
		}
		rec := c.callRec(p.from, tgt)
		for i := range p.lit {
			rec.add(i, p.lit[i], p.litFn[i], p.param[i])
		}
	}
	return lateRest
}

// localInfo is what one function body says about its locals' origins, for
// resolvePendings. Nested closure bodies are other functions and are not
// entered, except that a mut capture is recorded: the closure may write
// the captured local.
type localInfo struct {
	params    map[*hir.Local]bool
	captures  map[*hir.Local]bool
	inits     map[*hir.Local]hir.Expr // Let initializers within the body
	hasInit   map[*hir.Local]bool
	multi     map[*hir.Local]bool // defined more than once
	binds     map[*hir.Local]bool // match bindings and LetTuple destinations
	assigns   map[*hir.Local][]hir.Expr
	argPassed map[*hir.Local]bool // supplied as an argument to some call
	capMut    map[*hir.Local]bool // captured by mut borrow by a closure here
	memo      map[*hir.Local]bool // of external
}

func collectLocalInfo(h *hir.Func) *localInfo {
	in := &localInfo{
		params: map[*hir.Local]bool{}, captures: map[*hir.Local]bool{},
		inits: map[*hir.Local]hir.Expr{}, hasInit: map[*hir.Local]bool{},
		multi: map[*hir.Local]bool{}, binds: map[*hir.Local]bool{},
		assigns: map[*hir.Local][]hir.Expr{}, argPassed: map[*hir.Local]bool{},
		capMut: map[*hir.Local]bool{},
	}
	for _, p := range h.Params {
		in.params[p] = true
	}
	for _, p := range h.Captures {
		in.captures[p] = true
	}
	var walkVars func(v reflect.Value)
	walkVars = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.Var:
				if e.Local != nil {
					in.argPassed[e.Local] = true
				}
				return
			case *hir.Closure, *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walkVars(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walkVars(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walkVars(v.Index(i))
			}
		case reflect.Struct:
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walkVars(v.Field(i))
				}
			}
		}
	}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.Let:
				if e.Local != nil {
					if in.hasInit[e.Local] || in.binds[e.Local] {
						in.multi[e.Local] = true
					} else {
						in.hasInit[e.Local] = true
						in.inits[e.Local] = e.Init
					}
				}
			case *hir.LetTuple:
				for _, l := range e.Locals {
					if l != nil {
						if in.hasInit[l] {
							in.multi[l] = true
						}
						in.binds[l] = true
					}
				}
			case *hir.Assign:
				if loc := varLocalExpr(e.Place); loc != nil {
					in.assigns[loc] = append(in.assigns[loc], e.Value)
				}
			case *hir.BindPat:
				if e.Local != nil {
					in.binds[e.Local] = true
				}
			case *hir.Call:
				for _, a := range e.Args {
					walkVars(reflect.ValueOf(a))
				}
			case *hir.Go:
				for _, a := range e.Args {
					walkVars(reflect.ValueOf(a))
				}
			case *hir.Closure:
				for _, a := range e.Captured {
					if b, ok := a.(*hir.Borrow); ok && b.Mut {
						if loc := varLocalExpr(b.Place); loc != nil {
							in.capMut[loc] = true
						}
					}
				}
				return
			case *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walk(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if v.Type() == reflect.TypeOf(hir.BindPat{}) && v.CanInterface() {
				if bp, ok := v.Interface().(hir.BindPat); ok && bp.Local != nil {
					in.binds[bp.Local] = true
				}
			}
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(h.Body))
	return in
}

// external reports whether loc's value in this body may have come from
// outside internal definitions: loc is a parameter or capture, a match or
// destructure binding, defined more than once, handed to a call, mutably
// captured, assigned an external value anywhere in the body, or defined by
// a Let whose initializer is external, following Var-to-Var chains through
// Let initializers. A local with no Let initializer is external as well:
// shapes this does not classify default to external, never to internal.
func (in *localInfo) external(loc *hir.Local, visiting map[*hir.Local]bool) (out bool) {
	if loc == nil || visiting[loc] {
		return true
	}
	// A cycle answers true, and true goes all the way up, so what was found
	// once holds wherever it is asked again.
	if v, ok := in.memo[loc]; ok {
		return v
	}
	defer func() {
		if in.memo == nil {
			in.memo = map[*hir.Local]bool{}
		}
		in.memo[loc] = out
	}()
	if in.params[loc] || in.captures[loc] || in.binds[loc] || in.multi[loc] || in.argPassed[loc] || in.capMut[loc] {
		return true
	}
	visiting[loc] = true
	defer delete(visiting, loc)
	for _, v := range in.assigns[loc] {
		if in.exprExternal(v, visiting) {
			return true
		}
	}
	if !in.hasInit[loc] {
		return true
	}
	return in.exprExternal(in.inits[loc], visiting)
}

// exprExternal reports whether expression x's value may have come from
// outside the function's internal definitions. A FuncRef or Closure is
// internal, as is a call whose arguments carry nothing callable from
// outside: the callee's body is credited through dep edges. Anything not
// classified here is external.
func (in *localInfo) exprExternal(x hir.Expr, visiting map[*hir.Local]bool) bool {
	switch e := x.(type) {
	case nil:
		return true
	case *hir.Var:
		return in.external(e.Local, visiting)
	case *hir.FuncRef, *hir.Closure:
		return false
	case *hir.Call:
		for _, a := range e.Args {
			if typeMayCall(a.Type()) && in.exprExternal(a, visiting) {
				return true
			}
		}
		return false
	case *hir.Go:
		for _, a := range e.Args {
			if typeMayCall(a.Type()) && in.exprExternal(a, visiting) {
				return true
			}
		}
		return false
	case *hir.BlockExpr:
		if len(e.Block.Stmts) > 0 || e.Value == nil {
			return true
		}
		return in.exprExternal(e.Value, visiting)
	case *hir.Temp:
		return in.exprExternal(e.X, visiting)
	case *hir.Copy:
		return in.exprExternal(e.Place, visiting)
	case *hir.Move:
		return in.exprExternal(e.Place, visiting)
	case *hir.Borrow:
		return in.exprExternal(e.Place, visiting)
	default:
		return true
	}
}

// collectLocalFuncs records, per local defined in v by a Let whose
// initializer unwraps directly to a known function, that function. A
// local defined twice or assigned later is tainted and dropped.
func collectLocalFuncs(v reflect.Value, m map[*hir.Local]*hir.Func, taint map[*hir.Local]bool) {
	if !v.IsValid() {
		return
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		switch e := v.Interface().(type) {
		case *hir.Let:
			if e.Local != nil {
				if _, dup := m[e.Local]; dup || taint[e.Local] {
					taint[e.Local] = true
					delete(m, e.Local)
				} else if tgt := targetOf(e.Init); tgt != nil {
					m[e.Local] = tgt
				}
			}
		case *hir.Assign:
			if loc := varLocalExpr(e.Place); loc != nil {
				taint[loc] = true
				delete(m, loc)
			}
		case *hir.Func, *hir.Closure:
			return
		}
		if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
			return
		}
		if v.Elem().Kind() == reflect.Struct {
			collectLocalFuncs(v.Elem(), m, taint)
		}
		return
	}
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			collectLocalFuncs(v.Elem(), m, taint)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			collectLocalFuncs(v.Index(i), m, taint)
		}
	case reflect.Struct:
		vt := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if vt.Field(i).IsExported() {
				collectLocalFuncs(v.Field(i), m, taint)
			}
		}
	}
}

// targetOf unwraps an expression that is directly a known function.
func targetOf(x hir.Expr) *hir.Func {
	for x != nil {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.BlockExpr:
			if len(e.Block.Stmts) > 0 || e.Value == nil {
				return nil
			}
			x = e.Value
		case *hir.FuncRef:
			return e.Fn
		case *hir.Closure:
			return e.Fn
		default:
			return nil
		}
	}
	return nil
}

func varLocalExpr(x hir.Expr) *hir.Local {
	for x != nil {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.Var:
			return e.Local
		default:
			return nil
		}
	}
	return nil
}

// funcUses works out, for every declared function that was instantiated, what
// it reaches. Terminal functions of std cut the walk: their noted services
// are theirs, and what they call below the note does not reach their callers.
// broken says that the program has errors, so there is no MIR to see the drops in.
func (c *checker) funcUses(broken bool) map[ast.Pos]FuncUse {
	out := map[ast.Pos]FuncUse{}
	c.liveCache = map[liveParamKey]int{}
	defer func() { c.liveCache = nil }()
	var nodes []*hir.Func
	seenNode := map[*hir.Func]bool{}
	for _, h := range c.funcs {
		if h != nil && !seenNode[h] {
			seenNode[h] = true
			nodes = append(nodes, h)
		}
	}
	lateRest := c.resolvePendings()
	svc := map[*hir.Func]uint16{}
	terminal := map[*hir.Func]bool{}
	seedRest := map[*hir.Func]bool{}
	for _, h := range nodes {
		if notes, ok := c.terminalNote(h); ok {
			terminal[h] = true
			for _, s := range notes {
				if i := slices.Index(service.All, s); i >= 0 {
					svc[h] |= 1 << uint(i)
				}
			}
			continue
		}
		if c.externSeed(h) || c.ffiSeed(h) || c.indirectRest[h] || lateRest[h] {
			seedRest[h] = true
		}
	}
	edgeOf := map[*hir.Func][]*hir.Func{}
	captured := map[callEdge][]hir.Expr{}
	for _, h := range nodes {
		if !terminal[h] && !c.isConv(h) {
			edgeOf[h] = c.useEdges(h)
			closureCaptures(h, captured)
		}
	}
	// Adds the edges of the drops and of the interface values.
	given := c.closeNeeds(nodes, terminal, edgeOf, broken)
	bound := c.dispatchesBound(nodes)
	// Services do not depend on unknown, so their fixpoint runs alone;
	// the unknown fixpoint then runs on the same edges.
	for changed := true; changed; {
		changed = false
		for _, h := range nodes {
			if terminal[h] || c.isConv(h) {
				continue
			}
			var s uint16
			for _, g := range edgeOf[h] {
				s |= svc[g]
			}
			if s != svc[h] {
				svc[h], changed = s, true
			}
		}
	}
	// unkRest is unknown no parameter of the function explains (a user
	// extern, a func value from a field or a local); unkParam[i] is unknown
	// explained by calling the func value in parameter or capture i, directly
	// or through calls that forwarded it. A caller that supplied a literal
	// closure for parameter i does not inherit that unknown: the literal's
	// body is walked through the dep edge.
	unkRest := map[*hir.Func]bool{}
	unkParam := map[*hir.Func]map[int]bool{}
	for changed := true; changed; {
		changed = false
		for _, h := range nodes {
			if terminal[h] || c.isConv(h) {
				continue
			}
			r := seedRest[h]
			pm := map[int]bool{}
			for i := range c.indirectParam[h] {
				pm[i] = true
			}
			for _, g := range edgeOf[h] {
				if unkRest[g] {
					r = true
				}
				if len(unkParam[g]) == 0 {
					continue
				}
				rec := c.callArgs[callEdge{h, g}]
				for j := range unkParam[g] {
					if j >= len(g.Params) {
						// A closure calling what it captured: from h,
						// that is what h captured it from.
						if caps := captured[callEdge{h, g}]; j-len(g.Params) < len(caps) {
							if i, ok := sourceOf(h, caps[j-len(g.Params)]); ok {
								pm[i] = true
								continue
							}
						}
						r = true
						continue
					}
					if rec != nil && rec.seen[j] && rec.allLit[j] {
						// Every recorded call from h to g supplied a
						// literal for parameter j: its body was walked
						// through a dep edge of h, so g's unknown
						// through j does not reach h.
						continue
					}
					if rec == nil || !rec.seen[j] {
						// h reached g without a recorded direct call
						// supplying j (a closure body, a drop, a boxed
						// credit, a go wrapper): nothing here explains
						// the unknown as one of h's parameters.
						r = true
						continue
					}
					if rec.otherSrc[j] {
						r = true
					}
					for pi := range rec.paramSrc[j] {
						pm[pi] = true
					}
					if !rec.otherSrc[j] && len(rec.paramSrc[j]) == 0 {
						r = true
					}
				}
			}
			if r != unkRest[h] {
				unkRest[h], changed = r, true
			}
			if !maps.Equal(pm, unkParam[h]) {
				unkParam[h], changed = pm, true
			}
		}
	}
	// dist[h][i] is the fewest edges from h to a terminal with service i.
	dist := map[*hir.Func]map[int]int{}
	rev := map[*hir.Func][]*hir.Func{}
	for h, gs := range edgeOf {
		for _, g := range gs {
			rev[g] = append(rev[g], h)
		}
	}
	for i := range service.All {
		bit := uint16(1 << uint(i))
		d := map[*hir.Func]int{}
		var queue []*hir.Func
		for _, h := range nodes {
			if terminal[h] && svc[h]&bit != 0 {
				d[h] = 0
				queue = append(queue, h)
			}
		}
		for qi := 0; qi < len(queue); qi++ {
			cur := queue[qi]
			for _, pre := range rev[cur] {
				if _, ok := d[pre]; !ok {
					d[pre] = d[cur] + 1
					queue = append(queue, pre)
				}
			}
		}
		for h, dd := range d {
			if dist[h] == nil {
				dist[h] = map[int]int{}
			}
			dist[h][i] = dd
		}
	}
	groups := map[ast.Pos][]*hir.Func{}
	for _, h := range nodes {
		if o := c.owners[h]; o.decl != nil && !terminal[h] {
			groups[o.decl.Pos] = append(groups[o.decl.Pos], h)
		}
	}
	for pos, insts := range groups {
		var bits uint16
		unknown := false
		for _, h := range insts {
			bits |= svc[h]
			unknown = unknown || unkRest[h] || len(unkParam[h]) > 0 || given[h] || bound[h] || broken
		}
		fu := FuncUse{Unknown: unknown}
		for i, name := range service.All {
			if bits>>uint(i)&1 == 0 {
				continue
			}
			fu.Services = append(fu.Services, name)
			best, bestD := (*hir.Func)(nil), -1
			for _, h := range insts {
				if d, ok := dist[h][i]; ok && (bestD < 0 || d < bestD) {
					best, bestD = h, d
				}
			}
			if best != nil && bestD > 0 {
				if chain := c.viaChain(best, i, edgeOf, dist, unkParam); len(chain) > 0 {
					if fu.Via == nil {
						fu.Via = map[string][]string{}
					}
					fu.Via[name] = chain
				}
			}
		}
		out[pos] = fu
	}
	return out
}

// param call kinds, as paramCallKind finds them in a body.
const (
	paramCallNone = iota // no call through the parameter at all
	paramCallDead        // calls through it, but every one is in a branch a constant condition makes dead
	paramCallLive        // a call through it that can run
)

// paramCallValidated reports whether hf can be named as invoking the
// value it received for parameter pj: it calls through pj somewhere
// that can run, or it forwards pj to a callee that does (possibly
// through further forwarding), or that callee is a terminal for service
// i, which may call anything it is handed. unkParam alone is syntactic
// — a call under `if false` seeds it — so a chain may name the hop only
// when this corroborates it. A shape the body scan cannot see (a call
// through an alias local, or inside a nested closure) reads as no call:
// uncorroborated, the hop goes unnamed and the chain falls back to
// walking the distances, never naming it.
func (c *checker) paramCallValidated(h *hir.Func, pj, i int, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int, unkParam map[*hir.Func]map[int]bool, visiting map[liveParamKey]bool) bool {
	if c.paramCallKind(h, pj) == paramCallLive {
		return true
	}
	key := liveParamKey{h, pj}
	if visiting[key] {
		return false
	}
	visiting[key] = true
	for _, g := range edgeOf[h] {
		rec := c.callArgs[callEdge{h, g}]
		if rec == nil {
			continue
		}
		for _, pj2 := range slices.Sorted(maps.Keys(rec.paramSrc)) {
			if !rec.paramSrc[pj2][pj] || !unkParam[g][pj2] {
				continue
			}
			if dh, ok := dist[g][i]; ok && dh == 0 {
				return true
			}
			if c.paramCallValidated(g, pj2, i, edgeOf, dist, unkParam, visiting) {
				return true
			}
		}
	}
	return false
}

// paramCallKind reports how hf's body calls through its parameter idx:
// live (somewhere that can run), dead (only in branches a constant
// condition makes dead: the then of a constant-false if, the else of a
// constant-true one, the body of a loop with a constant-false
// condition), or none (no call through it the scan can see).
func (c *checker) paramCallKind(hf *hir.Func, idx int) int {
	if hf == nil || idx < 0 || idx >= len(hf.Params) || hf.Body == nil {
		return paramCallNone
	}
	key := liveParamKey{hf, idx}
	if c.liveCache != nil {
		if v, ok := c.liveCache[key]; ok {
			return v
		}
	}
	param := hf.Params[idx]
	constLocals := constBoolLocals(hf.Body)
	constCond := func(x hir.Expr) (bool, bool) {
		return constBoolExpr(x, constLocals, map[*hir.Local]bool{})
	}
	kind := paramCallNone
	var walk func(v reflect.Value, dead bool)
	walk = func(v reflect.Value, dead bool) {
		if kind == paramCallLive || !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.IfStmt:
				cb, isConst := constCond(e.Cond)
				walk(reflect.ValueOf(e.Cond), dead)
				if e.Then != nil {
					walk(reflect.ValueOf(e.Then), dead || (isConst && !cb))
				}
				if e.Else != nil {
					walk(reflect.ValueOf(e.Else), dead || (isConst && cb))
				}
				return
			case *hir.If:
				cb, isConst := constCond(e.Cond)
				walk(reflect.ValueOf(e.Cond), dead)
				if e.Then != nil {
					walk(reflect.ValueOf(e.Then), dead || (isConst && !cb))
				}
				if e.Else != nil {
					walk(reflect.ValueOf(e.Else), dead || (isConst && cb))
				}
				return
			case *hir.Loop:
				bodyDead := dead
				if e.Cond != nil {
					cb, isConst := constCond(e.Cond)
					walk(reflect.ValueOf(e.Cond), dead)
					bodyDead = dead || (isConst && !cb)
				}
				if e.Body != nil {
					walk(reflect.ValueOf(e.Body), bodyDead)
				}
				if e.Post != nil {
					walk(reflect.ValueOf(e.Post), bodyDead)
				}
				return
			case *hir.Call:
				if ptrThroughParam(e.Ptr, param) {
					if dead {
						kind = paramCallDead
					} else {
						kind = paramCallLive
						return
					}
				}
			case *hir.Go:
				if ptrThroughParam(e.Ptr, param) {
					if dead {
						kind = paramCallDead
					} else {
						kind = paramCallLive
						return
					}
				}
			case *hir.Closure, *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walk(v.Elem(), dead)
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem(), dead)
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), dead)
			}
		case reflect.Struct:
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walk(v.Field(i), dead)
				}
			}
		}
	}
	walk(reflect.ValueOf(hf.Body), false)
	if c.liveCache != nil {
		c.liveCache[key] = kind
	}
	return kind
}

// constBoolLocals is the first pass for constBoolExpr: the Let
// initializers of body for locals bound exactly once there — one Let, no
// Assign anywhere in the body, no other binding (LetTuple, pattern), and
// no mut borrow of the local (a &mut escape, or a closure capturing it by
// mut borrow, may rewrite it unseen). Anything else is absent, so a
// condition on it reads as unknown, never as a constant.
func constBoolLocals(body *hir.Block) map[*hir.Local]hir.Expr {
	inits := map[*hir.Local]hir.Expr{}
	tainted := map[*hir.Local]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			switch e := v.Interface().(type) {
			case *hir.Let:
				if e.Local != nil {
					if _, dup := inits[e.Local]; dup {
						tainted[e.Local] = true
					} else {
						inits[e.Local] = e.Init
					}
				}
			case *hir.LetTuple:
				for _, l := range e.Locals {
					if l != nil {
						tainted[l] = true
					}
				}
			case *hir.BindPat:
				if e.Local != nil {
					tainted[e.Local] = true
				}
			case *hir.Assign:
				if loc := varLocalExpr(e.Place); loc != nil {
					tainted[loc] = true
				}
			case *hir.Borrow:
				if e.Mut {
					if loc := varLocalExpr(e.Place); loc != nil {
						tainted[loc] = true
					}
				}
			case *hir.Closure:
				for _, a := range e.Captured {
					if b, ok := a.(*hir.Borrow); ok && b.Mut {
						if loc := varLocalExpr(b.Place); loc != nil {
							tainted[loc] = true
						}
					}
				}
				return
			case *hir.Func:
				return
			}
			if v.Type() == reflect.TypeOf(&hir.Func{}) || v.Elem().Type().PkgPath() == "github.com/anicoll/alloy/types" {
				return
			}
			if v.Elem().Kind() == reflect.Struct {
				walk(v.Elem())
			}
			return
		}
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if v.Type() == reflect.TypeOf(hir.BindPat{}) && v.CanInterface() {
				if bp, ok := v.Interface().(hir.BindPat); ok && bp.Local != nil {
					tainted[bp.Local] = true
				}
			}
			vt := v.Type()
			for i := 0; i < v.NumField(); i++ {
				if vt.Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(body))
	for loc := range tainted {
		delete(inits, loc)
	}
	return inits
}

// constBoolExpr reports the constant boolean value of x, through temps,
// conversions, bare blocks, negations and place reads (copy, move, borrow,
// deref), when x is one. A Var resolves through locals (see
// constBoolLocals) to its single Let initializer, recursively, so
// `b := false; if b` and `c := b; if c` fold as the literal does.
func constBoolExpr(x hir.Expr, locals map[*hir.Local]hir.Expr, visiting map[*hir.Local]bool) (bool, bool) {
	for x != nil {
		switch e := x.(type) {
		case *hir.Const:
			b, ok := e.V.(bool)
			return b, ok
		case *hir.Var:
			if e.Local == nil || visiting[e.Local] {
				return false, false
			}
			init, ok := locals[e.Local]
			if !ok {
				return false, false
			}
			visiting[e.Local] = true
			b, isConst := constBoolExpr(init, locals, visiting)
			delete(visiting, e.Local)
			return b, isConst
		case *hir.Temp:
			x = e.X
		case *hir.Conv:
			x = e.X
		case *hir.Copy:
			x = e.Place
		case *hir.Move:
			x = e.Place
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.BlockExpr:
			if e.Block == nil || len(e.Block.Stmts) > 0 || e.Value == nil {
				return false, false
			}
			x = e.Value
		case *hir.Unary:
			if e.Op != "!" {
				return false, false
			}
			b, ok := constBoolExpr(e.X, locals, visiting)
			return !b, ok
		default:
			return false, false
		}
	}
	return false, false
}

// ptrThroughParam reports whether x is exactly param, through borrows,
// derefs, copies, moves and temps.
func ptrThroughParam(x hir.Expr, param *hir.Local) bool {
	for x != nil {
		switch e := x.(type) {
		case *hir.Borrow:
			x = e.Place
		case *hir.Deref:
			x = e.X
		case *hir.Copy:
			x = e.Place
		case *hir.Move:
			x = e.Place
		case *hir.Temp:
			x = e.X
		case *hir.Var:
			return e.Local == param
		default:
			return false
		}
	}
	return false
}

// viaChain is the chain from start to a terminal with service i, without
// start itself. It prefers the calls start actually made: when a recorded
// call supplied a literal closure for a parameter the callee calls
// through, the walk routes through that callee first and then through the
// literal (pending), naming the helpers in between. Otherwise it walks
// down the distances, preferring recorded direct calls. A literal
// supplied through a local variable has no recorded target, so such a
// chain may still name only the terminal. If no route reaches a terminal,
// no chain is reported. Empty and repeated names are skipped, as in
// reached.
func (c *checker) viaChain(start *hir.Func, i int, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int, unkParam map[*hir.Func]map[int]bool) []string {
	var walk []*hir.Func
	pending := map[int]*hir.Func{}
	for cur := start; cur != nil; {
		walk = append(walk, cur)
		if d, ok := dist[cur][i]; ok && d == 0 {
			break
		}
		next, nextPending := c.chainStep(cur, i, pending, edgeOf, dist, unkParam)
		if next == nil {
			break
		}
		pending = nextPending
		cur = next
		if len(walk) > len(edgeOf)+2 {
			break
		}
	}
	if len(walk) == 0 {
		return nil
	}
	if d, ok := dist[walk[len(walk)-1]][i]; !ok || d != 0 {
		return nil
	}
	var chain []string
	for _, h := range walk[1:] {
		name := c.owners[h].name()
		if name != "" && (len(chain) == 0 || chain[len(chain)-1] != name) {
			chain = append(chain, name)
		}
	}
	return chain
}

// chainStep picks the next hop from cur, and the literal pending for it: a
// literal closure supplied for a parameter of the next hop that an earlier
// hop's recorded call provided.
func (c *checker) chainStep(cur *hir.Func, i int, pending map[int]*hir.Func, edgeOf map[*hir.Func][]*hir.Func, dist map[*hir.Func]map[int]int, unkParam map[*hir.Func]map[int]bool) (*hir.Func, map[int]*hir.Func) {
	// cur calls through a parameter a literal was supplied for: route
	// through a recorded forwarding call if there is one, else straight
	// to the literal. A cur with no distance to this service (a terminal
	// for another service, like os.Walk handed a literal) can only reach
	// it through the literal.
	_, curHasD := dist[cur][i]
	for _, j := range slices.Sorted(maps.Keys(pending)) {
		lit := pending[j]
		if !unkParam[cur][j] && curHasD {
			continue
		}
		// A forwarding hop may be named only if it actually invokes the
		// parameter it receives (its unkParam for that index, possibly
		// through its own forwarding, and a live call through it in its
		// body — unkParam alone is syntactic, seeded even under
		// `if false`) and, when it has a distance to this service of
		// its own, the literal is the next step toward it. A hop that
		// never calls the value must not be named as its invoker.
		for _, h := range edgeOf[cur] {
			rec := c.callArgs[callEdge{cur, h}]
			if rec == nil {
				continue
			}
			for _, pj := range slices.Sorted(maps.Keys(rec.paramSrc)) {
				if !rec.paramSrc[pj][j] || !unkParam[h][pj] {
					continue
				}
				if dh, ok := dist[h][i]; !ok || dh != 0 {
					if !c.paramCallValidated(h, pj, i, edgeOf, dist, unkParam, map[liveParamKey]bool{}) {
						continue
					}
				}
				if dh, ok := dist[h][i]; ok && dh > 0 {
					if dl, ok := dist[lit][i]; !ok || dl != dh-1 {
						continue
					}
				}
				return h, map[int]*hir.Func{pj: lit}
			}
		}
		return lit, map[int]*hir.Func{}
	}
	d, hasD := dist[cur][i]
	// A recorded call supplied a literal that reaches the service one
	// step closer: name the callee actually called, then the literal.
	// The callee must actually invoke that parameter (or be a terminal
	// for this service itself): a first recorded hop that never calls
	// the value it was handed must not be named as its invoker, and
	// unkParam alone does not prove invocation — a call under
	// `if false` seeds it without ever running.
	if hasD {
		for _, h := range edgeOf[cur] {
			rec := c.callArgs[callEdge{cur, h}]
			if rec == nil {
				continue
			}
			hTerm := false
			if dh, ok := dist[h][i]; ok && dh == 0 {
				hTerm = true
			}
			for _, pj := range slices.Sorted(maps.Keys(rec.litFns)) {
				hfs := rec.litFns[pj]
				if !hTerm && (!unkParam[h][pj] || !c.paramCallValidated(h, pj, i, edgeOf, dist, unkParam, map[liveParamKey]bool{})) {
					continue
				}
				var sorted []*hir.Func
				for hf := range hfs {
					sorted = append(sorted, hf)
				}
				slices.SortFunc(sorted, func(a, b *hir.Func) int { return strings.Compare(a.Sym, b.Sym) })
				for _, hf := range sorted {
					if dd, ok := dist[hf][i]; ok && dd == d-1 {
						return h, map[int]*hir.Func{pj: hf}
					}
				}
			}
		}
	}
	// Down the distances, preferring a recorded direct call.
	if hasD && d > 0 {
		var best *hir.Func
		for _, g := range edgeOf[cur] {
			if dd, ok := dist[g][i]; !ok || dd != d-1 {
				continue
			}
			if c.callArgs[callEdge{cur, g}] != nil {
				return g, map[int]*hir.Func{}
			}
			if best == nil {
				best = g
			}
		}
		if best != nil {
			return best, map[int]*hir.Func{}
		}
	}
	return nil, nil
}

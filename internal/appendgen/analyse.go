package appendgen

import (
	"fmt"
	"go/constant"
	gotypes "go/types"
	"sort"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// Analyse reports the storage generations of every append in application
// scope. It builds a shared analysis context; callers running several
// analyses over one load should use AnalyseWith.
func Analyse(prog *load.Program, version string) *Report {
	return AnalyseWith(analysis.Build(prog), version)
}

// AnalyseWith is Analyse over an existing shared context.
func AnalyseWith(ctx *analysis.Context, version string) *Report {
	g := ctx.Graph
	sums := ctx.Summaries
	rep := &Report{SchemaVersion: SchemaVersion, Tool: version}
	d := &decider{ctx: ctx}
	for _, fn := range g.Functions {
		if fn.Blocks == nil {
			continue
		}
		f := &funcAnalysis{g: g, sums: sums, decider: d, fn: fn, state: map[ssa.Value]*info{}, gens: map[any]*gen{}}
		f.run(rep)
	}
	sort.Slice(rep.Sites, func(i, j int) bool { return rep.Sites[i].ID < rep.Sites[j].ID })
	sort.Slice(rep.Generations, func(i, j int) bool { return rep.Generations[i].ID < rep.Generations[j].ID })
	summarise(rep)
	return rep
}

// gen is the working form of a Generation.
type gen struct {
	Generation
	prev map[*gen]bool
}

// info is the abstract state of one slice-typed value: which generations
// its storage may be, and its length and capacity when known.
type info struct {
	gens     map[*gen]bool
	len, cap Abstract
}

func (a Abstract) join(b Abstract) Abstract {
	if a.Known && b.Known && a.Value == b.Value {
		return a
	}
	return Abstract{}
}

type funcAnalysis struct {
	g    *flow.Graph
	sums effects.Summaries
	// decider asks the shared ownership decision.
	decider *decider
	fn      *ssa.Function
	state   map[ssa.Value]*info
	// gens interns generations by the value or call that creates them.
	gens    map[any]*gen
	order   []*gen
	appends []*ssa.Call
	// class records, per append, what it does and the generation it creates.
	class   map[*ssa.Call]Class
	created map[*ssa.Call]*gen
}

func (f *funcAnalysis) newGen(key any, kind string, pos string, owner string) *gen {
	if x, ok := f.gens[key]; ok {
		return x
	}
	x := &gen{Generation: Generation{Kind: kind, Function: f.fn.String(), Position: pos, Owner: owner}, prev: map[*gen]bool{}}
	f.gens[key] = x
	f.order = append(f.order, x)
	return x
}

func constInt(v ssa.Value) (int64, bool) {
	c, ok := v.(*ssa.Const)
	if !ok || c.Value == nil || c.Value.Kind() != constant.Int {
		return 0, false
	}
	n, ok := constant.Int64Val(c.Value)
	return n, ok
}

func isSliceType(t gotypes.Type) bool {
	_, ok := t.Underlying().(*gotypes.Slice)
	return ok
}

func isAppend(c *ssa.Call) bool {
	b, ok := c.Call.Value.(*ssa.Builtin)
	return ok && b.Name() == "append" && len(c.Call.Args) == 2
}

func builtinName(c *ssa.CallCommon) string {
	if b, ok := c.Value.(*ssa.Builtin); ok {
		return b.Name()
	}
	return ""
}

func (f *funcAnalysis) pos(i ssa.Instruction) string { return f.g.Position(i) }

// eval computes the abstract state of v from the current states of its
// operands. It is monotone, so iterating to a fixed point terminates.
func (f *funcAnalysis) eval(v ssa.Value) *info {
	get := func(x ssa.Value) *info {
		if s, ok := f.state[x]; ok {
			return s
		}
		return nil
	}
	unknown := func(kind, owner string) *info {
		x := f.newGen(v, kind, f.g.ValuePosition(v), owner)
		return &info{gens: map[*gen]bool{x: true}}
	}
	switch x := v.(type) {
	case *ssa.Const:
		if x.IsNil() {
			n := f.newGen("nil", KindNil, "", "exclusive")
			n.Length, n.Capacity = Abstract{Known: true}, Abstract{Known: true}
			return &info{gens: map[*gen]bool{n: true}, len: Abstract{Known: true}, cap: Abstract{Known: true}}
		}
	case *ssa.MakeSlice:
		a := f.newGen(v, KindAllocation, f.g.ValuePosition(v), "exclusive")
		l, lok := constInt(x.Len)
		c, cok := constInt(x.Cap)
		a.Length, a.Capacity = Abstract{lok, l}, Abstract{cok, c}
		return &info{gens: map[*gen]bool{a: true}, len: a.Length, cap: a.Capacity}
	case *ssa.Slice:
		if al, ok := x.X.(*ssa.Alloc); ok {
			if pt, ok := al.Type().Underlying().(*gotypes.Pointer); ok {
				if arr, ok := pt.Elem().Underlying().(*gotypes.Array); ok {
					// A constant-size make or a literal: new [N]T, then a
					// slice of it. Only a slice from the start has a known
					// length and capacity.
					a := f.newGen(al, KindAllocation, f.g.ValuePosition(al), "exclusive")
					var l, c Abstract
					if x.Low == nil {
						if x.High == nil {
							l = Abstract{Known: true, Value: arr.Len()}
						} else if h, ok := constInt(x.High); ok {
							l = Abstract{Known: true, Value: h}
						}
						if x.Max == nil {
							c = Abstract{Known: true, Value: arr.Len()}
						} else if m, ok := constInt(x.Max); ok {
							c = Abstract{Known: true, Value: m}
						}
					}
					a.Length, a.Capacity = l, c
					return &info{gens: map[*gen]bool{a: true}, len: l, cap: c}
				}
			}
			return unknown(KindUnknown, "unknown")
		}
		src := get(x.X)
		if src == nil {
			return nil
		}
		out := &info{gens: src.gens}
		if x.Low == nil && x.Max == nil {
			if x.High == nil {
				out.len, out.cap = src.len, src.cap
			} else if h, ok := constInt(x.High); ok {
				out.len, out.cap = Abstract{Known: true, Value: h}, src.cap
			} else {
				out.cap = src.cap
			}
		}
		return out
	case *ssa.Phi:
		var out *info
		for _, e := range x.Edges {
			s := get(e)
			if s == nil {
				continue
			}
			if out == nil {
				out = &info{gens: map[*gen]bool{}, len: s.len, cap: s.cap}
			} else {
				out.len, out.cap = out.len.join(s.len), out.cap.join(s.cap)
			}
			for k := range s.gens {
				out.gens[k] = true
			}
		}
		return out
	case *ssa.Call:
		if isAppend(x) {
			return f.evalAppend(x, get(x.Call.Args[0]))
		}
	case *ssa.Parameter:
		return unknown(KindBorrowed, "borrowed")
	}
	return unknown(KindUnknown, "unknown")
}

// appendCount is the number of elements an append adds, when known.
func (f *funcAnalysis) appendCount(c *ssa.Call) Abstract {
	arg := c.Call.Args[1]
	if sl, ok := arg.(*ssa.Slice); ok {
		if al, ok := sl.X.(*ssa.Alloc); ok {
			if pt, ok := al.Type().Underlying().(*gotypes.Pointer); ok {
				if arr, ok := pt.Elem().Underlying().(*gotypes.Array); ok {
					return Abstract{Known: true, Value: arr.Len()}
				}
			}
		}
	}
	if k, ok := arg.(*ssa.Const); ok && k.Value != nil && k.Value.Kind() == constant.String {
		return Abstract{Known: true, Value: int64(len(constant.StringVal(k.Value)))}
	}
	if s, ok := f.state[arg]; ok && isSliceType(arg.Type()) {
		return s.len
	}
	return Abstract{}
}

func (f *funcAnalysis) evalAppend(c *ssa.Call, op *info) *info {
	if op == nil {
		return nil
	}
	n := f.appendCount(c)
	newGen := f.newGen(c, KindAppend, f.pos(c), "exclusive")
	for p := range op.gens {
		if p.Kind != KindNil {
			newGen.prev[p] = true
		}
	}
	add := func(a, b Abstract) Abstract {
		if a.Known && b.Known {
			return Abstract{Known: true, Value: a.Value + b.Value}
		}
		return Abstract{}
	}
	switch {
	case n.Known && n.Value == 0:
		f.class[c] = AppendInPlace
		return &info{gens: op.gens, len: op.len, cap: op.cap}
	case n.Known && op.len.Known && op.cap.Known && op.len.Value+n.Value <= op.cap.Value:
		f.class[c] = AppendInPlace
		return &info{gens: op.gens, len: add(op.len, n), cap: op.cap}
	case n.Known && op.cap.Known && (op.len.Known && op.len.Value+n.Value > op.cap.Value || op.cap.Value == 0):
		f.class[c] = AppendReplaces
		f.created[c] = newGen
		return &info{gens: map[*gen]bool{newGen: true}, len: add(op.len, n)}
	}
	f.class[c] = AppendMayReplace
	f.created[c] = newGen
	gens := map[*gen]bool{newGen: true}
	for p := range op.gens {
		gens[p] = true
	}
	return &info{gens: gens, len: add(op.len, n)}
}

func (f *funcAnalysis) run(rep *Report) {
	f.class = map[*ssa.Call]Class{}
	f.created = map[*ssa.Call]*gen{}
	var values []ssa.Value
	for _, b := range f.fn.Blocks {
		for _, ins := range b.Instrs {
			if c, ok := ins.(*ssa.Call); ok && isAppend(c) {
				f.appends = append(f.appends, c)
			}
			if v, ok := ins.(ssa.Value); ok && isSliceType(v.Type()) {
				values = append(values, v)
			}
		}
	}
	if len(f.appends) == 0 {
		return
	}
	// Seed constants and parameters reached as operands.
	for _, b := range f.fn.Blocks {
		for _, ins := range b.Instrs {
			for _, op := range ins.Operands(nil) {
				if op == nil || *op == nil {
					continue
				}
				if _, isFn := (*op).(*ssa.Function); isFn {
					continue
				}
				if isSliceType((*op).Type()) {
					switch (*op).(type) {
					case *ssa.Const, *ssa.Parameter:
						values = append(values, *op)
					}
				}
			}
		}
	}
	// Iterate to a true fixpoint: widen is monotone over a finite lattice
	// (generations only accumulate, lengths only become unknown).
	for {
		changed := false
		for _, v := range values {
			ns := f.eval(v)
			if ns == nil {
				continue
			}
			if old, ok := f.state[v]; ok && sameInfo(old, ns) {
				continue
			}
			if old, ok := f.state[v]; ok {
				// Keep the analysis monotone: never lose generations or
				// precision once widened.
				ns = widen(old, ns)
				if sameInfo(old, ns) {
					continue
				}
			}
			f.state[v] = ns
			changed = true
		}
		if !changed {
			break
		}
	}
	f.finish(rep)
}

func sameInfo(a, b *info) bool {
	if a.len != b.len || a.cap != b.cap || len(a.gens) != len(b.gens) {
		return false
	}
	for k := range a.gens {
		if !b.gens[k] {
			return false
		}
	}
	return true
}

func widen(old, ns *info) *info {
	out := &info{gens: map[*gen]bool{}, len: old.len.join(ns.len), cap: old.cap.join(ns.cap)}
	for k := range old.gens {
		out.gens[k] = true
	}
	for k := range ns.gens {
		out.gens[k] = true
	}
	return out
}

func (f *funcAnalysis) finish(rep *Report) {
	// Previous edges are recorded on append generations as they are created;
	// a generation reachable from itself is loop carried.
	reach := func(from *gen) bool {
		seen := map[*gen]bool{}
		var walk func(*gen) bool
		walk = func(x *gen) bool {
			for p := range x.prev {
				if p == from {
					return true
				}
				if !seen[p] {
					seen[p] = true
					if walk(p) {
						return true
					}
				}
			}
			return false
		}
		return walk(from)
	}
	for _, x := range f.order {
		if x.Kind == KindAppend && reach(x) {
			x.LoopCarried = true
		}
	}
	idOf := map[*gen]string{}
	n := 0
	ordered := append([]*gen(nil), f.order...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Position != ordered[j].Position {
			return ordered[i].Position < ordered[j].Position
		}
		return ordered[i].Kind < ordered[j].Kind
	})
	for _, x := range ordered {
		if x.Kind == KindNil {
			continue
		}
		n++
		idOf[x] = fmt.Sprintf("%s#g%d", f.fn.String(), n)
	}
	ids := func(set map[*gen]bool) []string {
		var out []string
		for x := range set {
			if id, ok := idOf[x]; ok {
				out = append(out, id)
			}
		}
		sort.Strings(out)
		return out
	}
	for _, x := range ordered {
		id, ok := idOf[x]
		if !ok {
			continue
		}
		gg := x.Generation
		gg.ID = id
		gg.Previous = ids(x.prev)
		rep.Generations = append(rep.Generations, gg)
	}
	for _, c := range f.appends {
		st := f.state[c]
		op := f.state[c.Call.Args[0]]
		if st == nil || op == nil {
			continue
		}
		site := Site{
			ID:       fmt.Sprintf("%s@%s", f.fn.String(), f.pos(c)),
			Function: f.fn.String(),
			Position: f.pos(c),
			InLoop:   flow.BlockInLoop(c.Block()),
			Class:    f.class[c],
			Operand:  ids(op.gens),
			Result:   ids(st.gens),
		}
		if cg := f.created[c]; cg != nil {
			site.Created = idOf[cg]
		}
		f.decide(&site, c, op, st)
		f.decider.authorise(&site, c)
		rep.Sites = append(rep.Sites, site)
	}
}

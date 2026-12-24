// Package reusecheck looks for memory that is still in use after it was given
// back: to a sync.Pool, or to a buffer that is truncated and filled again
// (#193). It reads the program and changes nothing.
//
// Each function is run once on abstract objects, with a summary for its
// callers. What is not followed is listed as a gap, never counted as clean.
package reusecheck

import (
	"cmp"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/load"
)

// The kinds of finding.
const (
	UseAfterPut      = "use_after_put"
	ReturnedAfterPut = "returned_after_put"
	DoublePut        = "double_put"
	EscapedBeforePut = "escaped_before_put"
	StaleReuse       = "stale_reuse"
)

// Confidence of a finding.
const (
	// Definite: every path to the misuse gives the memory back first, and the
	// misused value can be nothing else.
	Definite = "definite"
	// Possible: one of the two does not hold, or is not known.
	Possible = "possible"
)

// Results of a run.
const (
	ResultFindings = "findings"               // at least one is definite
	ResultPossible = "possible_findings_only" // none is definite
	ResultGaps     = "no_findings_with_gaps"
	ResultNone     = "no_findings"
)

// Step is one event on the way to a finding.
type Step struct {
	What     string `json:"what"`
	Position string `json:"position,omitempty"`
}

// Finding is one misuse.
type Finding struct {
	Code       string `json:"code"`
	Confidence string `json:"confidence"`
	Function   string `json:"function"`
	Position   string `json:"position"`
	Message    string `json:"message"`
	Fix        string `json:"fix"`
	// Path leads from where the memory comes from to the misuse, in the order
	// in which the events happen.
	Path []Step `json:"path"`
}

// Gap is a call that got pooled memory and was not followed.
type Gap struct {
	Callee   string `json:"callee"`
	Function string `json:"function"`
	Position string `json:"position"`
	Path     []Step `json:"path,omitempty"`
}

// Report is the result for the root packages.
type Report struct {
	Result    string    `json:"result"`
	Functions int       `json:"functions"` // checked
	Gets      int       `json:"pool_gets"`
	Puts      int       `json:"pool_puts"`
	Resets    int       `json:"buffer_resets"` // like buf = buf[:0]
	Findings  []Finding `json:"findings"`
	// Possible is the number of possible findings, also when a caller leaves
	// them out of Findings.
	Possible int   `json:"possible_findings"`
	Gaps     []Gap `json:"gaps"`
	// Unfollowed are the functions of the root packages that were not checked.
	Unfollowed []string `json:"unfollowed,omitempty"`
	// Assumed are the functions that were taken to keep nothing they are given,
	// because their documentation says so.
	Assumed []string `json:"assumed,omitempty"`
}

type findingKey struct {
	code string
	at   token.Pos // where the memory was given back
}

type rawFinding struct {
	code     string
	fn       *ssa.Function
	pos      token.Pos
	path     []step
	definite bool
}

type gapKey struct {
	pos    token.Pos
	callee string
}

type rawGap struct {
	callee string
	step   step
}

// Check runs on the root packages of prog, which should be loaded with
// load.Options.Dependencies: without it no call into another package is
// followed.
func Check(prog *load.Program) *Report {
	a := &analyser{prog: prog, objects: map[object]*object{}, summaries: map[*ssa.Function]*summary{}, gaps: map[gapKey]rawGap{}, gapIn: map[gapKey]*ssa.Function{}, assumed: map[string]bool{}, found: map[*ssa.Function]map[findingKey]*rawFinding{}}
	a.resets = truncations(prog.Packages)

	roots := map[*ssa.Package]bool{}
	a.roots = roots
	for _, p := range prog.Roots {
		if p != nil {
			roots[p] = true
		}
	}
	rep := &Report{Findings: []Finding{}, Gaps: []Gap{}}
	var fns []*ssa.Function
	for fn := range ssautil.AllFunctions(prog.SSA) {
		if len(fn.Blocks) == 0 || fn.Synthetic != "" && fn.Origin() == nil && fn.Parent() == nil || !roots[packageOf(fn)] {
			continue
		}
		if fn.TypeParams().Len() > len(fn.TypeArgs()) {
			continue // its instances are checked
		}
		fns = append(fns, fn)
	}
	// Not by Pos: the files get theirs in the order in which they were parsed.
	fset := prog.SSA.Fset
	slices.SortFunc(fns, func(x, y *ssa.Function) int {
		p, q := fset.Position(x.Pos()), fset.Position(y.Pos())
		return cmp.Or(cmp.Compare(p.Filename, q.Filename), cmp.Compare(p.Offset, q.Offset), cmp.Compare(x.String(), y.String()))
	})
	position := func(p token.Pos) string {
		if !p.IsValid() {
			return ""
		}
		return fset.Position(p).String()
	}
	var steps func(e *step) []Step
	steps = func(e *step) []Step {
		out := []Step{{e.what, position(e.pos)}}
		if e.inner != nil {
			out = append(out, steps(e.inner)...)
		}
		return out
	}
	seen := map[string]bool{}
	for _, fn := range fns {
		rep.Functions++
		for _, b := range fn.Blocks {
			for _, i := range b.Instrs {
				switch i := i.(type) {
				case ssa.CallInstruction:
					switch calleeName(i.Common()) {
					case "(*sync.Pool).Get":
						rep.Gets++
					case "(*sync.Pool).Put":
						rep.Puts++
					}
				case *ssa.Slice:
					if a.resets[i.Pos()] {
						rep.Resets++
					}
				}
			}
		}
		if a.summarise(fn) == nil {
			rep.Unfollowed = append(rep.Unfollowed, fn.String())
			continue
		}
		for _, r := range a.found[fn] {
			f := Finding{Code: r.code, Confidence: Possible, Function: fn.String(), Position: position(r.pos), Message: messages[r.code], Fix: fixes[r.code]}
			if r.definite {
				f.Confidence = Definite
			}
			for _, e := range r.path {
				f.Path = append(f.Path, steps(&e)...)
			}
			// Instances of a generic function have the same lines.
			if key := f.Code + f.Position; !seen[key] {
				seen[key] = true
				rep.Findings = append(rep.Findings, f)
			}
		}
	}
	slices.SortFunc(rep.Findings, func(x, y Finding) int {
		return cmp.Or(cmp.Compare(x.Confidence, y.Confidence), cmp.Compare(x.Position, y.Position), cmp.Compare(x.Code, y.Code))
	})
	for _, f := range rep.Findings {
		if f.Confidence == Possible {
			rep.Possible++
		}
	}
	for k, g := range a.gaps {
		fn := a.gapIn[k]
		if !roots[packageOf(fn)] {
			continue
		}
		rep.Gaps = append(rep.Gaps, Gap{g.callee, fn.String(), position(k.pos), steps(&g.step)})
	}
	slices.SortFunc(rep.Gaps, func(x, y Gap) int {
		return cmp.Or(cmp.Compare(x.Position, y.Position), cmp.Compare(x.Callee, y.Callee), cmp.Compare(x.Function, y.Function))
	})
	rep.Assumed = slices.Sorted(maps.Keys(a.assumed))
	switch {
	case len(rep.Findings) > rep.Possible:
		rep.Result = ResultFindings
	case rep.Possible > 0:
		rep.Result = ResultPossible
	case len(rep.Gaps)+len(rep.Unfollowed) > 0:
		rep.Result = ResultGaps
	default:
		rep.Result = ResultNone
	}
	return rep
}

var messages = map[string]string{
	UseAfterPut:      "memory is used after it went back to the pool; another user of the pool may be writing to it",
	ReturnedAfterPut: "the result points into memory that is already back in the pool",
	DoublePut:        "the same value goes back to the pool twice, so two later Gets can return the same memory",
	EscapedBeforePut: "something else still holds the memory when it goes back to the pool",
	StaleReuse:       "a slice of the earlier contents is still used after the buffer is truncated and filled again",
}

var fixes = map[string]string{
	UseAfterPut:      "copy what is needed before Put, or move Put after the last use",
	ReturnedAfterPut: "return a copy (bytes.Clone, slices.Clone or string), or let the caller put the value back",
	DoublePut:        "put the value back on exactly one place of each path; a deferred Put already covers every return",
	EscapedBeforePut: "store or send a copy, or put the value back only when the other holder is done",
	StaleReuse:       "copy the earlier contents before the buffer is reused, or use a new buffer",
}

func packageOf(fn *ssa.Function) *ssa.Package {
	if fn == nil {
		return nil
	}
	if o := fn.Origin(); o != nil {
		fn = o
	}
	for fn.Parent() != nil {
		fn = fn.Parent()
		if o := fn.Origin(); o != nil {
			fn = o
		}
	}
	return fn.Pkg
}

func (f *frame) short(fn *ssa.Function) string {
	var from *types.Package
	if p := packageOf(f.fn); p != nil {
		from = p.Pkg
	}
	return fn.RelString(from)
}

// position is the position of i, or of the closest thing that has one.
func position(i ssa.Instruction) token.Pos {
	if i.Pos().IsValid() {
		return i.Pos()
	}
	for _, v := range i.Operands(nil) { // for x := range f
		if c, ok := (*v).(*ssa.MakeClosure); ok {
			return c.Fn.Pos()
		}
		if fn, ok := (*v).(*ssa.Function); ok && fn.Parent() == i.Parent() {
			return fn.Pos()
		}
	}
	for _, v := range i.Operands(nil) {
		if *v != nil && (*v).Pos().IsValid() && (*v).Parent() == i.Parent() {
			return (*v).Pos()
		}
	}
	instrs := i.Block().Instrs
	for k := slices.Index(instrs, i); k >= 0; k-- {
		if instrs[k].Pos().IsValid() {
			return instrs[k].Pos()
		}
	}
	return i.Parent().Pos()
}

// find records a finding, one for each place that gives memory back: the first
// use after it, or the return on the same line.
func (f *frame) find(code string, back token.Pos, r rawFinding) {
	if !f.report {
		return
	}
	k := findingKey{"", back}
	if code == EscapedBeforePut || code == DoublePut {
		k.code = code
	}
	r.code, r.fn = code, f.fn
	in := f.found[f.fn]
	if in == nil {
		in = map[findingKey]*rawFinding{}
		f.found[f.fn] = in
	}
	have := in[k]
	if have == nil {
		have = &r
		in[k] = have
	} else if have.pos != r.pos {
		line := func(p token.Pos) int { return f.prog.SSA.Fset.Position(p).Line }
		returned := code == ReturnedAfterPut && have.code == UseAfterPut && line(have.pos) == line(r.pos)
		if (have.definite || !r.definite) && !returned {
			return
		}
		*have = r
		f.hits[have] = 0
	} else {
		have.definite = have.definite && r.definite
	}
	f.hits[have]++
}

// origin says where o comes from.
func (f *frame) origin(o *object) []step {
	o = o.root()
	at, _ := o.site.(ssa.Instruction)
	what := "made"
	if k, ok := o.site.(resultKey); ok {
		at, what = k.call, "returned by "+calleeName(k.call.(ssa.CallInstruction).Common())
	}
	if o.kind == acquired {
		if what == "made" {
			what = "taken from the pool"
		} else {
			what = "taken from the pool, " + what
		}
	}
	if at == nil {
		if v, ok := o.site.(ssa.Value); ok && (o.kind == param || o.kind == global) {
			return []step{{what: "held by " + v.Name(), pos: v.Pos()}}
		}
		return nil
	}
	return []step{{what: what, pos: position(at)}}
}

// use checks a read, a write or a handover of what r points to.
func (f *frame) use(s *state, r refs, at ssa.Instruction, how string) {
	if len(r) > 0 {
		f.useStep(s, r, step{what: how, pos: position(at)}, true)
	}
}

func (f *frame) useStep(s *state, r refs, e step, sure bool) {
	f.useAs(s, UseAfterPut, r, e, sure)
	for x := range r {
		if _, ok := s.released[x.obj]; ok || !x.obj.symbolic() {
			continue
		}
		if _, ok := f.sum.used[x.obj]; !ok {
			f.sum.used[x.obj] = e
		}
	}
}

func (f *frame) useAs(s *state, code string, r refs, e step, sure bool) {
	if !f.report {
		return
	}
	for _, x := range sortedRefs(r) {
		if rel, ok := s.released[x.obj]; ok {
			if rel.as != nil && x.as != nil && rel.as != x.as {
				continue // it cannot be both
			}
			if e.inner != nil && !allReleased(s, r) {
				continue
			}
			f.find(code, rel.step.pos, rawFinding{pos: e.pos, definite: sure && f.covers(rel, s, r),
				path: append(f.origin(x.obj), rel.step, e)})
			return
		}
		if t, ok := s.truncated[x.obj]; ok && x.gen.stale && t.dirty {
			f.find(StaleReuse, t.step.pos, rawFinding{pos: t.step.pos,
				path: append(f.origin(x.obj), t.step, e)})
			return
		}
	}
}

// allReleased reports whether everything that r can be was given back. What
// callees do is joined over their branches, so with a part of r there is little
// reason to think that it is the part at hand.
func allReleased(s *state, r refs) bool {
	for x := range r {
		if _, ok := s.released[x.obj]; !ok {
			return false
		}
	}
	return true
}

// covers reports whether r is certainly the memory that was released.
func (f *frame) covers(rel release, s *state, r refs) bool {
	// More than one object can be the parts of a struct, or what one buffer
	// holds after different appends.
	objs := r.objects()
	same := rel.value != nil && f.sole(s, objs) == rel.value
	for x := range r {
		have, ok := s.released[x.obj]
		switch site := x.obj.root().site.(type) {
		case resultKey:
			if position(site.call) == have.step.pos {
				return false // the same call made it and gave it back, so it may stand for two things
			}
		case ssa.CallInstruction, place, anywhere:
			if x.obj.root().kind == unknown {
				return false // one name for all that lies deeper than maxDepth, or that is not known
			}
		}
		if !ok || x.elem || !have.must || !have.gens[x.gen] || len(have.group) > 1 && (len(have.group) != len(objs) || !same && (!have.content || s.separate(have.group))) {
			return false
		}
	}
	return true
}

// separate reports whether two variables or fields can hold different objects of
// group, as after a swap of two buffers. What a buffer holds before and after it
// grew is also two objects, but only the later one is in use.
func (s *state) separate(group map[*object]bool) bool {
	var one *object
	several := map[place]bool{}
	split := false
	look := func(r refs) int {
		objs := r.objects()
		n := 0
		var last *object
		for o := range objs {
			if group[o] {
				n++
				last = o
			}
		}
		if n == 1 {
			split = split || one != nil && one != last
			one = last
		}
		return n
	}
	for _, r := range s.regs {
		look(r)
	}
	for p, c := range s.mem {
		_, back := s.released[p.obj]
		if n := look(c.refs); n > 1 && !back {
			several[p] = true
		}
	}
	return split || len(several) > 1
}

// sole returns the value that the instruction at hand works on, if only one of
// its operands can be the objects.
func (f *frame) sole(s *state, objs map[*object]bool) ssa.Value {
	var found ssa.Value
	var operands []*ssa.Value
	if f.inCall {
		operands = []*ssa.Value{&f.arg}
	} else if f.at != nil {
		operands = f.at.Operands(nil)
	}
	for _, op := range operands {
		if *op == nil || !maps.Equal(f.get(s, *op).objects(), objs) {
			continue
		}
		v := base(*op)
		if found != nil && found != v {
			return nil
		}
		found = v
	}
	if i, ok := found.(ssa.Instruction); ok && f.loops[i.Block()] {
		return nil // it can be another one in each round
	}
	return found
}

// base returns the value that v is, or is the address of a part of.
func base(v ssa.Value) ssa.Value {
	for {
		switch x := v.(type) {
		case *ssa.MakeInterface:
			v = x.X
		case *ssa.ChangeInterface:
			v = x.X
		case *ssa.ChangeType:
			v = x.X
		case *ssa.FieldAddr:
			v = x.X
		case *ssa.IndexAddr:
			v = x.X
		default:
			return v
		}
	}
}

// release puts what r points to back in a pool, with the buffers that it holds.
func (f *frame) release(s *state, r refs, must bool, e step, at ssa.Instruction) {
	group := map[*object]bool{}
	gens := map[*object]map[generation]bool{}
	for x := range r {
		if x.path != "" {
			f.note(rawGap{callee: "Put of a part of a value", step: e})
			continue
		}
		if _, ok := x.obj.site.(anywhere); ok {
			f.note(rawGap{callee: "Put of a value that is not followed", step: e})
			continue
		}
		if x.obj.kind == unknown && loads(x.obj.site) {
			// An element, or below maxDepth: it has another name at each load.
			f.note(rawGap{callee: "Put of a value that is not followed", step: e})
		}
		must = must && !x.elem
		group[x.obj] = true
		if gens[x.obj] == nil {
			gens[x.obj] = map[generation]bool{}
		}
		gens[x.obj][x.gen] = true
	}
	for _, o := range sortedObjects(group) {
		if rel, ok := s.released[o]; ok && (e.inner == nil || allReleased(s, r)) {
			first := rel.step
			f.find(DoublePut, first.pos, rawFinding{pos: e.pos, definite: must && f.covers(rel, s, r), path: append(f.origin(o), first, e)})
			break
		}
	}
	value := f.sole(s, group)
	var mark func(o *object, must bool, gens map[generation]bool, group map[*object]bool, depth int)
	as := map[*object]*types.TypeName{}
	for x := range r {
		as[x.obj] = x.as
	}
	mark = func(o *object, must bool, gens map[generation]bool, group map[*object]bool, depth int) {
		if x, ok := s.shared[o]; ok {
			f.find(EscapedBeforePut, e.pos, rawFinding{pos: x.pos, definite: must && len(group) == 1, path: append(f.origin(o), x, e)})
		}
		if have, ok := s.released[o]; ok && have.must {
			return
		}
		if f.report && o.symbolic() {
			f.sum.puts[o] = true
		}
		s.released[o] = release{step: e, must: must, group: group, gens: gens, as: as[o], content: depth < 3, value: value}
		if depth == 0 {
			return
		}
		held := map[place]content{}
		for p, c := range s.mem {
			if p.obj == o && c.buffer {
				held[p] = c
			}
		}
		for _, p := range sortedPlaces(held) {
			c := held[p]
			kids, kgens := c.refs.objects(), map[generation]bool{}
			for x := range c.refs {
				kgens[x.gen] = true
			}
			for _, x := range sortedObjects(kids) {
				// A slice of the caller can be in the value for the length of a
				// call. In a Put of &b it is the value.
				if _, many := x.site.(anywhere); !many && x != o && (!x.symbolic() || x.within(o) || o.kind == fresh && p.path == "") {
					// With two wrappers only one of the buffers goes back.
					mark(x, must && len(group) == 1, kgens, kids, depth-1)
				}
			}
		}
	}
	for _, o := range sortedObjects(group) {
		mark(o, must, gens[o], group, 3)
	}
	_ = at
}

// loads reports whether site reads a place in memory.
func loads(site any) bool {
	switch i := site.(type) {
	case *ssa.UnOp:
		return i.Op == token.MUL
	case *ssa.Lookup, *ssa.Next, resultKey: // a call like b.At() can give the same one again
		return true
	}
	return false
}

// leave checks what a return hands to the caller, and what stays behind.
func (f *frame) leave(s *state, ret *ssa.Return) {
	if !f.report {
		return
	}
	for _, v := range ret.Results {
		r := f.get(s, v)
		f.useAs(s, ReturnedAfterPut, r, step{what: "returned", pos: position(ret)}, true)
		f.useAs(s, ReturnedAfterPut, f.inside(s, r), step{what: "returned inside another value", pos: position(ret)}, false)
	}
	for _, p := range sortedPlaces(s.mem) {
		c := s.mem[p]
		if c.written == nil || !p.obj.outlives() || back(s, p.obj) {
			continue
		}
		at := step{what: "stored in " + f.placeName(p), pos: position(c.written)}
		for _, x := range sortedRefs(c.refs) {
			rel, ok := s.released[x.obj]
			if _, direct := c.written.(*ssa.Store); !direct && !allReleased(s, c.refs) {
				break
			}
			if !ok || x.obj.kind == loaded && x.obj.parent == p.obj && x.obj.path == p.path {
				continue
			}
			f.find(EscapedBeforePut, rel.step.pos, rawFinding{pos: at.pos, definite: p.obj.isGlobal() && f.covers(rel, s, c.refs), path: append(f.origin(x.obj), at, rel.step)})
			break
		}
	}
}

// back reports whether o, or what it was loaded from, is in a pool again.
func back(s *state, o *object) bool {
	for ; ; o = o.parent {
		if _, ok := s.released[o]; ok {
			return true
		}
		if o.kind != loaded {
			return false
		}
	}
}

// inside returns what the values made here that r points to hold.
func (f *frame) inside(s *state, r refs) refs {
	return s.held(r, func(o *object) bool { return o.kind == fresh || o.kind == made || o.kind == closure })
}

// held returns what the objects of r for which open holds have in them.
func (s *state) held(r refs, open func(*object) bool) refs {
	var out refs
	seen := map[*object]bool{}
	next := r.objects()
	for range 3 {
		var more refs
		for o := range next {
			if seen[o] || !open(o) {
				continue
			}
			seen[o] = true
			for p, c := range s.mem {
				if p.obj == o {
					more = union(more, c.refs)
				}
			}
		}
		out = union(out, more)
		next = more.objects()
	}
	return out
}

func (f *frame) placeName(p place) string {
	o := p.obj.root()
	if v, ok := o.site.(ssa.Value); ok && (o.kind == param || o.kind == global) {
		// The type of a parameter gives the names of the fields.
		var parts []string
		for x := p.obj; ; x = x.parent {
			if x.kind != loaded {
				break
			}
			parts = append(parts, x.path)
		}
		t, out := v.Type(), v.Name()
		slices.Reverse(parts)
		for _, part := range append(parts, p.path) {
			t, out = fieldName(t, out, part)
		}
		return out
	}
	return "memory from elsewhere"
}

// fieldName follows path, such as ".2.0[]", from a value of type t called name.
func fieldName(t types.Type, name, path string) (types.Type, string) {
	for path != "" && t != nil {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t = p.Elem()
		}
		switch {
		case strings.HasPrefix(path, "[]"):
			name, path = name+"[...]", path[2:]
			if e, ok := t.Underlying().(interface{ Elem() types.Type }); ok {
				t = e.Elem()
			} else {
				t = nil
			}
		case path[0] == '.':
			end := 1
			for end < len(path) && path[end] >= '0' && path[end] <= '9' {
				end++
			}
			n, _ := strconv.Atoi(path[1:end])
			path = path[end:]
			st, ok := t.Underlying().(*types.Struct)
			if !ok || n >= st.NumFields() {
				return nil, name
			}
			name, t = name+"."+st.Field(n).Name(), st.Field(n).Type()
		default:
			return t, name
		}
	}
	if p, ok := t.(*types.Pointer); ok {
		return p, name
	}
	return t, name
}

// gap records that o was given to code that is not followed.
func (f *frame) gap(o *object, g rawGap) {
	if !f.report {
		return
	}
	puts := false
	if fn := functionOf(o); fn != nil {
		sum := f.summarise(fn)
		puts = sum != nil && len(sum.puts) > 0
	}
	if puts || o.root().kind == acquired {
		f.note(g)
	}
	if o.symbolic() {
		if _, ok := f.sum.gaps[o]; !ok {
			f.sum.gaps[o] = g
		}
	}
}

// note lists a call that is not followed, whatever it was given.
func (f *frame) note(g rawGap) {
	k := gapKey{g.step.pos, g.callee}
	if _, ok := f.gaps[k]; !ok && f.report {
		f.gaps[k], f.gapIn[k] = g, f.fn
	}
}

func (f *frame) assume(name string) {
	if f.report {
		if p := packageOf(f.fn); p != nil && f.roots[p] {
			f.assumed[name] = true
		}
	}
}

func sitePos(o *object) token.Pos {
	o = o.root()
	switch s := o.site.(type) {
	case resultKey:
		return position(s.call) + token.Pos(s.slot)
	case ssa.Instruction:
		return position(s)
	case ssa.Value:
		return s.Pos()
	}
	return 0
}

func compareObjects(x, y *object) int {
	if x == y {
		return 0
	}
	if c := cmp.Or(cmp.Compare(x.kind, y.kind), cmp.Compare(x.depth, y.depth), cmp.Compare(sitePos(x), sitePos(y)), cmp.Compare(x.path, y.path)); c != 0 {
		return c
	}
	// What one call made at several places.
	p, _ := x.root().site.(resultKey)
	q, _ := y.root().site.(resultKey)
	if p.callee == nil || q.callee == nil {
		return cmp.Compare(p.stored.path, q.stored.path)
	}
	return compareObjects(p.callee, q.callee)
}

func sortedObjects[V any](m map[*object]V) []*object {
	return slices.SortedStableFunc(maps.Keys(m), compareObjects)
}

func sortedRefs(r refs) []ref {
	return slices.SortedStableFunc(maps.Keys(r), func(x, y ref) int {
		return cmp.Or(compareObjects(x.obj, y.obj), cmp.Compare(x.path, y.path))
	})
}

func sortedPlaces(m map[place]content) []place {
	return slices.SortedStableFunc(maps.Keys(m), func(x, y place) int {
		return cmp.Or(compareObjects(x.obj, y.obj), cmp.Compare(x.path, y.path))
	})
}

// sortDefers puts the last one first, which is the order in which they run.
func sortDefers(list []*ssa.Defer) {
	slices.SortFunc(list, func(x, y *ssa.Defer) int {
		if x.Block() != y.Block() {
			return cmp.Compare(y.Block().Index, x.Block().Index)
		}
		return cmp.Compare(slices.Index(y.Block().Instrs, ssa.Instruction(y)), slices.Index(x.Block().Instrs, ssa.Instruction(x)))
	})
}

// truncations returns the slice expressions that start a buffer over: the
// result goes back to where the slice came from, as in buf = buf[:0] or
// b.buf = append(b.buf[:0], x...). In out := buf[:0] both are in use on
// purpose, so that is none.
func truncations(roots []*packages.Package) map[token.Pos]bool {
	out := map[token.Pos]bool{}
	packages.Visit(roots, nil, func(p *packages.Package) {
		if p.TypesInfo == nil {
			return
		}
		small := func(e ast.Expr) bool {
			v := p.TypesInfo.Types[e].Value
			return v != nil && v.Kind() == constant.Int
		}
		isZero := func(e ast.Expr) bool {
			v := p.TypesInfo.Types[e].Value
			return v != nil && constant.Sign(v) == 0
		}
		for _, f := range p.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok || as.Tok != token.ASSIGN || len(as.Lhs) != len(as.Rhs) {
					return true
				}
				for i, e := range as.Rhs {
					e = ast.Unparen(e)
					if c, ok := e.(*ast.CallExpr); ok && len(c.Args) > 0 {
						if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok && id.Name == "append" {
							e = ast.Unparen(c.Args[0])
						}
					}
					x, ok := e.(*ast.SliceExpr)
					if ok && (x.Low == nil || isZero(x.Low)) && x.High != nil && x.Max == nil && small(x.High) &&
						types.ExprString(ast.Unparen(x.X)) == types.ExprString(ast.Unparen(as.Lhs[i])) {
						out[x.Lbrack] = true
					}
				}
				return true
			})
		}
	})
	return out
}

// full reports x[:0:0], which leaves no room to append.
func full(i *ssa.Slice) bool {
	c, ok := i.Max.(*ssa.Const)
	return ok && c.Value != nil && constant.Sign(c.Value) == 0
}

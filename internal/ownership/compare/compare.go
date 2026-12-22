// Package compare compares what Alloy's analyses currently decide about the
// same allocation (issue #171, step A1). Each engine classifies uses, calls
// and retention with its own code; this package runs them all over one shared
// context and lists the allocations on which they differ.
//
// It is a measurement. No command, analysis or backend imports it, and
// nothing it reports authorises or declines a rewrite.
package compare

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/check"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/reuse"
	"github.com/anicoll/alloy/internal/slotgen"
)

// Engines, in report order.
const (
	EngineFlow     = "flow"     // deep trace over all in-scope callees
	EngineEffects  = "effects"  // local trace plus callee summaries
	EngineIterlife = "iterlife" // per-iteration confinement
	EngineRegion   = "region"   // points-to escapes of the site's region
	EngineAppend   = "appendgen"
	EngineSlot     = "slotgen"
	// EngineHolder is not a current engine: it is the existing deep trace
	// started at every address of a slot container instead of at an
	// allocation, to see what flow already knows about the slots.
	EngineHolder = "holder-trace"
	// EngineAST is the reuse backend's own opinion when it is told that every
	// analysis authorised the site: what it alone would still stop.
	EngineAST = "reuse-ast"
)

// Opinion is one engine's answer about one allocation. OK means the engine
// saw nothing that keeps the storage reachable or that it could not follow;
// otherwise Codes says what it saw. An engine with no answer has no Opinion.
type Opinion struct {
	Engine string   `json:"engine"`
	OK     bool     `json:"ok"`
	Codes  []string `json:"codes,omitempty"`
}

// Row is every opinion about one canonical allocation.
type Row struct {
	ID       allocid.ID `json:"allocation_id"`
	InLoop   bool       `json:"in_loop"`
	Opinions []Opinion  `json:"opinions"`
	// Rewritten lists the strategies that rewrite the allocation today, each
	// run alone with default trust and without the compiler stack filter.
	Rewritten []string `json:"rewritten,omitempty"`
	// ReleasesOverlap is set when some completed path of a release candidate
	// passes more than one proposed release (F120-4).
	ReleasesOverlap bool `json:"releases_overlap,omitempty"`
}

// Differs reports whether one engine accepts what another does not.
func (r *Row) Differs() bool {
	ok, no := false, false
	for _, o := range r.Opinions {
		ok = ok || o.OK
		no = no || !o.OK
	}
	return ok && no
}

// Unsafe reports whether the allocation is rewritten today although the deep
// trace or the callee summaries hold a blocker for it.
func (r *Row) Unsafe() bool {
	if len(r.Rewritten) == 0 {
		return false
	}
	for _, o := range r.Opinions {
		if (o.Engine == EngineFlow || o.Engine == EngineEffects) && !o.OK {
			return true
		}
	}
	return false
}

func (r *Row) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s", r.ID.String())
	for _, o := range r.Opinions {
		v := "ok"
		if !o.OK {
			v = strings.Join(o.Codes, ",")
		}
		fmt.Fprintf(&b, " | %s: %s", o.Engine, v)
	}
	if len(r.Rewritten) > 0 {
		fmt.Fprintf(&b, " | REWRITTEN by %s", strings.Join(r.Rewritten, ","))
	}
	return b.String()
}

type comparer struct {
	ctx  *analysis.Context
	rows []*Row
	// byPos lists the rows at one file:line:col; several are generic
	// instantiations of one source allocation.
	byPos map[string][]*Row
	byIns map[ssa.Instruction]*Row
	byID  map[string]*Row
	// slotStore holds the instructions slotgen reports as slot stores.
	slotStore map[ssa.Instruction]slotgen.Site
}

// ownSlotStore replaces a trace's store_escape when the store is the slot
// store itself: the operation -slots rewrites, which only the slot analysis
// can answer for.
const ownSlotStore = "own_slot_store"

// Compare runs every engine over prog and returns one row per slice, struct
// or array allocation and per growing append.
func Compare(prog *load.Program) ([]*Row, error) {
	c := &comparer{ctx: analysis.Build(prog), byPos: map[string][]*Row{}, byIns: map[ssa.Instruction]*Row{}, byID: map[string]*Row{}}
	slots := slotgen.AnalyseWith(c.ctx, "compare")
	c.findSlotStores(slots)
	for _, s := range c.ctx.AllocSites() {
		if s.Kind != "make_slice" && s.Kind != "alloc" {
			continue
		}
		if a, ok := s.Instr.(*ssa.Alloc); ok && !a.Heap {
			continue
		}
		r := c.row(s.Key, s.Instr, s.Position, s.InLoop)
		tr := c.ctx.Graph.TraceFrom(s, map[ssa.Value][]string{s.Value: {"alloc"}}, flow.DeepMode)
		r.add(EngineFlow, c.traceCodes(tr, nil))
		r.add(EngineEffects, c.localCodes(s.Value, s, nil))
		r.ReleasesOverlap = releasesOverlap(check.Check(c.ctx.Graph, s, tr, c.ctx.Summaries))
		if iv := iterlife.Analyse(c.ctx.Graph, s, c.ctx.Summaries); iv.Eligibility != iterlife.NotApplicable {
			var codes []string
			for _, x := range iv.Reasons {
				codes = append(codes, x.Code)
			}
			r.add(EngineIterlife, codes)
		}
	}
	implicit, _ := c.ctx.Graph.ImplicitSites()
	for _, s := range implicit {
		call, ok := s.Instr.(*ssa.Call)
		if !ok || s.Class != flow.ImplicitAppendGrowth {
			continue
		}
		r := c.row(s.Key, call, c.ctx.Graph.Position(call), s.InLoop)
		start := map[ssa.Value][]string{call: {"append"}}
		// The growing append of the same slice is the operation itself.
		self := func(ins ssa.Instruction, v ssa.Value) bool {
			x, ok := ins.(*ssa.Call)
			if !ok || len(x.Call.Args) != 2 || x.Call.Args[0] != v {
				return false
			}
			b, ok := x.Call.Value.(*ssa.Builtin)
			return ok && b.Name() == "append"
		}
		r.add(EngineFlow, c.traceCodes(c.ctx.Graph.TraceFrom(nil, start, flow.DeepMode), self))
		r.add(EngineEffects, c.localCodes(call, nil, self))
	}
	regions := region.AnalyseWith(c.ctx, "compare")
	c.regions(regions)
	appends := appendgen.AnalyseWith(c.ctx, "compare")
	c.appends(appends)
	c.slots()
	if err := c.backend(regions, appends, slots); err != nil {
		return nil, err
	}
	for _, r := range c.rows {
		order := []string{EngineFlow, EngineEffects, EngineIterlife, EngineRegion, EngineAppend, EngineSlot, EngineHolder, EngineAST}
		sort.SliceStable(r.Opinions, func(i, j int) bool {
			return slices.Index(order, r.Opinions[i].Engine) < slices.Index(order, r.Opinions[j].Engine)
		})
	}
	sort.Slice(c.rows, func(i, j int) bool { return c.rows[i].ID.String() < c.rows[j].ID.String() })
	return c.rows, nil
}

func (c *comparer) row(id allocid.ID, ins ssa.Instruction, pos string, inLoop bool) *Row {
	r := &Row{ID: id, InLoop: inLoop}
	c.rows = append(c.rows, r)
	c.byIns[ins], c.byID[id.String()] = r, r
	if pos != "" {
		c.byPos[pos] = append(c.byPos[pos], r)
	}
	return r
}

// add records an engine's codes, merging with what it already said.
func (r *Row) add(engine string, codes []string) {
	for i := range r.Opinions {
		if o := &r.Opinions[i]; o.Engine == engine {
			o.Codes = uniq(append(o.Codes, codes...))
			o.OK = len(o.Codes) == 0
			return
		}
	}
	r.Opinions = append(r.Opinions, Opinion{Engine: engine, OK: len(codes) == 0, Codes: uniq(codes)})
}

func uniq(in []string) []string {
	out := slices.Clone(in)
	sort.Strings(out)
	return slices.Compact(out)
}

func (c *comparer) traceCodes(tr *flow.Trace, ignore func(ssa.Instruction, ssa.Value) bool) []string {
	var out []string
	for _, b := range tr.Blockers {
		if ignore != nil && ignore(b.Instr, b.Value) {
			continue
		}
		if _, ok := c.slotStore[b.Instr]; ok {
			out = append(out, ownSlotStore)
			continue
		}
		out = append(out, b.Code)
	}
	return out
}

// localCodes is the answer the effect summaries give for a value allocated in
// a function: its local uses, and for each call what the callee's summary
// says, following results that derive from the argument.
func (c *comparer) localCodes(v ssa.Value, site *flow.AllocSite, ignore func(ssa.Instruction, ssa.Value) bool) []string {
	g, sums := c.ctx.Graph, c.ctx.Summaries
	starts := map[ssa.Value][]string{v: {"alloc"}}
	var tr *flow.Trace
	for added := true; added; {
		added = false
		tr = g.TraceFrom(site, starts, flow.LocalMode)
		for _, e := range tr.Edges {
			s := sums[e.Callee]
			if e.Kind != "call" || s == nil {
				continue
			}
			for res := range s.ReturnsFromParam {
				if !s.ReturnsArgAsResult(res, e.ArgIndex) {
					continue
				}
				if rv := g.ResultValue(e.Instr, res); rv != nil && starts[rv] == nil {
					starts[rv], added = []string{"result"}, true
				}
			}
		}
	}
	out := c.traceCodes(tr, ignore)
	if len(tr.Returns) > 0 {
		out = append(out, "returned")
	}
	if len(tr.Captures) > 0 {
		out = append(out, "captured")
	}
	for _, e := range tr.Edges {
		if e.ArgIndex < 0 {
			continue
		}
		out = append(out, calleeCodes(sums, e)...)
	}
	return out
}

func calleeCodes(sums effects.Summaries, e flow.CallEdge) []string {
	if e.Kind != "call" {
		return []string{"passed_to_" + e.Kind}
	}
	if e.Callee == nil {
		return []string{"callee_dynamic"}
	}
	s := sums[e.Callee]
	switch {
	case s == nil || len(s.Params) <= e.ArgIndex:
		return []string{"callee_no_summary"}
	case s.Params[e.ArgIndex].Retained && !s.Known:
		return []string{"callee_unknown"}
	case s.Params[e.ArgIndex].Retained:
		return []string{"callee_retains"}
	case s.Params[e.ArgIndex].Spawned:
		return []string{"callee_spawns"}
	}
	return nil
}

// regions gives every member the answer about its whole region: a member held
// by another member leaves with it, and the escape is recorded on the holder.
func (c *comparer) regions(rep *region.Report) {
	for _, p := range rep.Regions {
		for _, m := range p.Members {
			r := c.byID[m.Site]
			if r == nil {
				continue
			}
			var codes []string
			for _, al := range p.ExternalAliases {
				codes = append(codes, al.Kind)
			}
			if p.Lifetime.Scope == region.ScopeLoopCarried {
				codes = append(codes, "loop_carried")
			}
			r.add(EngineRegion, codes)
		}
	}
}

func (c *comparer) appends(rep *appendgen.Report) {
	pos := map[string]string{}
	for _, g := range rep.Generations {
		pos[g.ID] = g.Function + "@" + g.Position
	}
	at := map[string][]*Row{}
	for p, rows := range c.byPos {
		for _, r := range rows {
			at[r.ID.Function+"@"+p] = append(at[r.ID.Function+"@"+p], r)
		}
	}
	for _, s := range rep.Sites {
		var codes []string
		if !slices.Contains(s.Eligible, appendgen.GrowthReuse) {
			for _, b := range s.Blockers {
				if b.Strategy == appendgen.GrowthReuse {
					codes = append(codes, b.Code)
				}
			}
		}
		about := map[string]bool{s.Function + "@" + s.Position: true}
		for _, id := range s.Operand {
			about[pos[id]] = true
		}
		for k := range about {
			for _, r := range at[k] {
				r.add(EngineAppend, codes)
			}
		}
	}
}

// findSlotStores joins slotgen's stores back to their instructions.
func (c *comparer) findSlotStores(rep *slotgen.Report) {
	at := map[string]slotgen.Site{}
	for _, s := range rep.Sites {
		at[s.Function+"@"+s.Position] = s
	}
	c.slotStore = map[ssa.Instruction]slotgen.Site{}
	for _, fn := range c.ctx.Graph.Functions {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				switch ins.(type) {
				case *ssa.Store, *ssa.MapUpdate:
					if s, ok := at[fn.String()+"@"+c.ctx.Graph.Position(ins)]; ok {
						c.slotStore[ins] = s
					}
				}
			}
		}
	}
}

// slots attributes each slot store to the allocation it stores.
func (c *comparer) slots() {
	for ins, s := range c.slotStore {
		var val ssa.Value
		switch x := ins.(type) {
		case *ssa.Store:
			val = x.Val
		case *ssa.MapUpdate:
			val = x.Value
		}
		for {
			sl, ok := val.(*ssa.Slice)
			if !ok {
				break
			}
			val = sl.X
		}
		def, ok := val.(ssa.Instruction)
		if !ok || c.byIns[def] == nil {
			continue
		}
		var codes []string
		for _, b := range s.Blockers {
			codes = append(codes, b.Code)
		}
		c.byIns[def].add(EngineSlot, codes)
		c.byIns[def].add(EngineHolder, c.holderCodes(ins))
	}
}

// holderCodes traces the container a slot store writes to.
func (c *comparer) holderCodes(store ssa.Instruction) []string {
	st, ok := store.(*ssa.Store)
	if !ok {
		return []string{"not_an_array_slot"}
	}
	ia, ok := st.Addr.(*ssa.IndexAddr)
	if !ok {
		return []string{"not_an_array_slot"}
	}
	same, converts := sameHolder(ia.X)
	if same == nil {
		return []string{"holder_not_identified"}
	}
	g := c.ctx.Graph
	known := map[*ssa.Function]bool{}
	for _, fn := range g.Functions {
		known[fn] = true
	}
	pkgs := map[*ssa.Package]bool{}
	for _, p := range c.ctx.Prog.Roots {
		pkgs[p] = true
	}
	starts := map[ssa.Value][]string{}
	var codes []string
	for fn := range ssautil.AllFunctions(c.ctx.Prog.SSA) {
		if fn.Pkg == nil || !known[fn] && !pkgs[fn.Pkg] {
			continue
		}
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				if converts(ins) {
					codes = append(codes, "holder_type_converted")
				}
				for _, op := range append(ins.Operands(nil), valueOf(ins)) {
					if op == nil || *op == nil || !same(*op) {
						continue
					}
					if !known[fn] {
						codes = append(codes, "accessor_not_analysed")
					}
					starts[*op] = []string{"holder"}
					if ld, ok := ins.(*ssa.UnOp); ok && ld.Op == token.MUL && len(*ld.Referrers()) > 0 {
						codes = append(codes, "holder_copied")
					}
				}
			}
		}
	}
	tr := g.TraceFrom(nil, starts, flow.DeepMode)
	for _, b := range tr.Blockers {
		if b.Instr != store && !viaStringCopy(b.Path) {
			codes = append(codes, b.Code)
		}
	}
	for _, r := range tr.Returns {
		if !viaStringCopy(r.Path) {
			codes = append(codes, "returned")
		}
	}
	return codes
}

// viaStringCopy reports whether a witness path crosses string([]byte), which
// copies. The trace follows it as an alias; the four local classifiers do not.
func viaStringCopy(path []string) bool {
	return slices.ContainsFunc(path, func(s string) bool {
		return strings.HasPrefix(s, "convert convert string <- []byte")
	})
}

func valueOf(ins ssa.Instruction) *ssa.Value {
	if v, ok := ins.(ssa.Value); ok {
		return &v
	}
	return nil
}

// sameHolder matches every address of the container x addresses (the same
// variable, or the same field of the same type), and the conversions that
// reach the same memory under another type name.
func sameHolder(x ssa.Value) (same func(ssa.Value) bool, converts func(ssa.Instruction) bool) {
	switch x := x.(type) {
	case *ssa.Global:
		return func(v ssa.Value) bool { return v == ssa.Value(x) }, func(ssa.Instruction) bool { return false }
	case *ssa.FieldAddr:
		owner := deref(x.X.Type())
		same = func(v ssa.Value) bool {
			fa, ok := v.(*ssa.FieldAddr)
			return ok && fa.Field == x.Field && types.Identical(deref(fa.X.Type()), owner)
		}
		converts = func(ins ssa.Instruction) bool {
			ct, ok := ins.(*ssa.ChangeType)
			return ok && types.Identical(deref(ct.X.Type()), owner) != types.Identical(deref(ct.Type()), owner)
		}
		return same, converts
	}
	return nil, nil
}

func deref(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

// backend runs the source rewriter once per strategy with the real analyses,
// and once with every analysis forced to authorise.
func (c *comparer) backend(regions *region.Report, appends *appendgen.Report, slots *slotgen.Report) error {
	prog := c.ctx.Prog
	plans := reclaim.BuildFrom(lifetime.AnalyseWith(c.ctx, "compare"), c.ctx, "compare")

	allPlans := *plans
	allPlans.Plans = slices.Clone(plans.Plans)
	for i := range allPlans.Plans {
		allPlans.Plans[i].Strategy = reclaim.BufferReuse
		allPlans.Plans[i].Verification.Static = reclaim.StaticSatisfied
	}
	allAppends := *appends
	allAppends.Sites = slices.Clone(appends.Sites)
	for i := range allAppends.Sites {
		allAppends.Sites[i].Eligible = []appendgen.Strategy{appendgen.GrowthReuse}
	}
	allSlots := *slots
	allSlots.Sites = slices.Clone(slots.Sites)
	for i := range allSlots.Sites {
		allSlots.Sites[i].Eligible = []slotgen.Strategy{slotgen.SlotReuse}
	}

	declOf := c.growthDecls()
	for _, run := range []struct {
		name   string
		opts   reuse.Options
		forced bool
	}{
		{"bytes", reuse.Options{Plans: plans}, false},
		{"regions", reuse.Options{Plans: plans, Regions: regions}, false},
		{"growth", reuse.Options{Plans: plans, Growth: true, Appends: appends}, false},
		{"slots", reuse.Options{Plans: plans, Slots: slots}, false},
		{"typed", reuse.Options{Plans: plans, Typed: plans}, false},
		{"bytes", reuse.Options{Plans: &allPlans}, true},
		{"growth", reuse.Options{Plans: plans, Growth: true, Appends: &allAppends}, true},
		{"slots", reuse.Options{Plans: plans, Slots: &allSlots}, true},
		{"typed", reuse.Options{Plans: plans, Typed: plans, TypedSeed: reuse.SeedForceLifetime}, true},
	} {
		res, err := reuse.Transform(prog.Packages, run.opts)
		if err != nil {
			return fmt.Errorf("%s: %w", run.name, err)
		}
		for _, s := range res.Sites {
			kind := map[string]string{"": "bytes", "growth": "growth", "slot": "slots", "typed_record": "typed", "typed_slice": "typed"}[s.Kind]
			if s.Region != "" {
				kind = "regions"
			}
			if kind != run.name {
				continue
			}
			for _, r := range c.rowsFor(s, declOf) {
				switch {
				case run.forced && s.Transformed:
					r.add(EngineAST, nil)
				case run.forced:
					r.add(EngineAST, []string{"ast:" + reasonCode(s.Reason)})
				case s.Transformed && !slices.Contains(r.Rewritten, kind):
					r.Rewritten = append(r.Rewritten, kind)
				}
			}
		}
	}
	return nil
}

// reasonCode shortens a backend reason to its fixed part.
func reasonCode(s string) string {
	s, _, _ = strings.Cut(s, ":")
	return strings.ReplaceAll(s, " ", "_")
}

// rowsFor finds the allocations a backend site is about. The backend reports
// the allocation for bytes, but the declaration for growth and the statement
// for typed and declined slot sites, so those are joined through the source.
func (c *comparer) rowsFor(s reuse.Site, declOf map[string][]string) []*Row {
	if s.Kind == "growth" {
		var out []*Row
		for _, p := range declOf[s.Position] {
			out = append(out, c.byPos[p]...)
		}
		return out
	}
	if rows := c.byPos[s.Position]; len(rows) > 0 || s.Kind == "" || s.Kind == "slot" {
		return rows
	}
	want, ok := allocid.ParsePositionString(s.Position)
	if !ok {
		return nil
	}
	// Typed: the allocations on the statement's first line. Two source
	// allocations there are ambiguous and give no answer.
	var out []*Row
	cols := map[int]bool{}
	for _, r := range c.rows {
		if r.ID.File == want.File && r.ID.Line == want.Line && (r.ID.Kind == "alloc" || r.ID.Kind == "make_slice") {
			out = append(out, r)
			cols[r.ID.Column] = true
		}
	}
	if len(cols) != 1 {
		return nil
	}
	return out
}

// growthDecls maps a slice variable's declaration to its appends.
func (c *comparer) growthDecls() map[string][]string {
	out := map[string][]string{}
	for _, pkg := range c.ctx.Prog.Packages {
		at := func(p token.Pos) string {
			q := pkg.Fset.Position(p)
			return fmt.Sprintf("%s:%d:%d", q.Filename, q.Line, q.Column)
		}
		for _, f := range pkg.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				fun, ok := call.Fun.(*ast.Ident)
				if !ok || fun.Name != "append" {
					return true
				}
				if id, ok := call.Args[0].(*ast.Ident); ok {
					if v, ok := pkg.TypesInfo.Uses[id].(*types.Var); ok {
						out[at(v.Pos())] = append(out[at(v.Pos())], at(call.Lparen))
					}
				}
				return true
			})
		}
	}
	return out
}

// releasesOverlap reports whether a path from the entry of a terminal function
// to a return passes two of its release points.
func releasesOverlap(v check.Verdict) bool {
	if !v.Candidate {
		return false
	}
	byFunc := map[*ssa.Function][]ssa.Instruction{}
	for _, r := range v.Releases {
		byFunc[r.Func] = append(byFunc[r.Func], r.Instr)
	}
	for _, rels := range byFunc {
		for _, a := range rels {
			for _, b := range rels {
				if a != b && (a.Block() == b.Block() || reaches(a.Block(), b.Block())) {
					return true
				}
			}
		}
	}
	return false
}

func reaches(from, to *ssa.BasicBlock) bool {
	seen := map[*ssa.BasicBlock]bool{}
	stack := slices.Clone(from.Succs)
	for len(stack) > 0 {
		b := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if b == to {
			return true
		}
		if !seen[b] {
			seen[b] = true
			stack = append(stack, b.Succs...)
		}
	}
	return false
}

package slotgen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/allocid"
	shared "github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
)

// StoredAllocation returns the instruction that allocates the value a slot
// store puts in, or nil when the value does not come from one in this function.
func StoredAllocation(store ssa.Instruction) ssa.Instruction {
	var v ssa.Value
	switch x := store.(type) {
	case *ssa.Store:
		v = x.Val
	case *ssa.MapUpdate:
		v = x.Value
	}
	for {
		sl, ok := v.(*ssa.Slice)
		if !ok {
			break
		}
		v = sl.X
	}
	switch x := v.(type) {
	case *ssa.MakeSlice:
		return x
	case *ssa.Alloc:
		return x
	case *ssa.Call:
		if builtinName(&x.Call) == "append" {
			return x
		}
	}
	return nil
}

// obligationOf names what each blocker of this package leaves open.
var obligationOf = map[string]string{
	ReaderReturns: ownership.OldValueDead, ReaderRetains: ownership.OldValueDead, ReaderUnknown: ownership.OldValueDead,
	SurvivingReader: ownership.OldValueDead, ConcurrentAccess: ownership.OldValueDead,
	ValueBorrowed: ownership.OwnedStorage, ValueUnknown: ownership.OwnedStorage, ValueAliased: ownership.OwnedStorage, ForeignStorage: ownership.OwnedStorage,
	ContainerEscapes: ownership.NoPublication, ContainerCopied: ownership.NoRetention, ReflectReach: ownership.NoUnknownEffect,
}

// storedFacts finds the facts about the allocation an instruction makes.
func storedFacts(ctx *shared.Context, set *ownership.Set) func(ssa.Instruction) *ownership.Facts {
	var byInstr map[ssa.Instruction]func() *ownership.Facts
	return func(ins ssa.Instruction) *ownership.Facts {
		if byInstr == nil {
			byInstr = map[ssa.Instruction]func() *ownership.Facts{}
			for _, s := range ctx.AllocSites() {
				byInstr[s.Instr] = func() *ownership.Facts { return set.Allocation(s) }
			}
			implicit, _ := ctx.Graph.ImplicitSites()
			for _, s := range implicit {
				if s.Class == flow.ImplicitAppendGrowth {
					byInstr[s.Instr] = func() *ownership.Facts { return set.Growth(s) }
				}
			}
		}
		if f := byInstr[ins]; ins != nil && f != nil {
			return f()
		}
		return nil
	}
}

// declared analyses every function the packages declare, called or not, and
// asks for the shared decision on each store. Its verdicts only restrict what
// the ordinary graph found: see require.
func declared(ctx *shared.Context, version string) *Report {
	known := map[*ssa.Function]bool{}
	for _, fn := range ctx.Graph.Functions {
		known[fn] = true
	}
	if slices.ContainsFunc(flow.Runnable(ctx.Prog).Functions, func(fn *ssa.Function) bool { return !known[fn] }) {
		ctx = shared.BuildDeclared(ctx.Prog)
	}
	rep := analyse(ctx, version)
	decide(ctx, ownership.New(ctx), rep)
	return rep
}

func decide(ctx *shared.Context, set *ownership.Set, rep *Report) {
	stored := storedFacts(ctx, set)
	stores := map[string][]ssa.Instruction{}
	for i := range rep.Sites {
		if s := &rep.Sites[i]; s.Op == "replace" {
			stores[s.Root] = append(stores[s.Root], s.Store)
		}
	}
	if len(stores) == 0 {
		return
	}
	calls := newCallGraph(ctx.Prog.SSA, set)
	orders := map[string][]ownership.Blocker{}
	for i := range rep.Sites {
		s := &rep.Sites[i]
		if s.Op != "replace" {
			continue
		}
		facts := stored(StoredAllocation(s.Store))
		if facts == nil {
			// Not allocated here: there is no allocation to name.
			facts = &ownership.Facts{ID: allocid.ID{Function: s.Function}}
		}
		if _, done := orders[s.Root]; !done {
			orders[s.Root] = oldValues(set, calls, stores[s.Root])
		}
		s.order = orders[s.Root]
		op := ownership.Operation{Strategy: ownership.Slots, Name: "replace-slot-value-in-place", At: s.Store}
		s.Decision = set.Decide(facts.With(set.Holder(s.Store)), op, s.obligations()...)
	}
}

// require keeps a store of rep eligible only if every decision about it in
// build, another analysis of the same source, authorises it. A store that
// build does not have, or a build that could not be analysed, declines.
func require(rep, build *Report, failure error, where string) {
	at := map[string][]*Site{}
	if build != nil {
		for i := range build.Sites {
			if s := &build.Sites[i]; s.Decision != nil {
				at[s.Position] = append(at[s.Position], s)
			}
		}
	}
	for i := range rep.Sites {
		s := &rep.Sites[i]
		if s.Op != "replace" {
			continue
		}
		same := at[s.Position]
		var open []ownership.Blocker
		for _, x := range same {
			open = append(open, x.Decision.Open()...)
			if s.Decision == nil && x.Function == s.Function {
				s.Decision = x.Decision
			}
		}
		switch {
		case failure != nil:
			open = []ownership.Blocker{{Name: TestsNotAnalysed, Source: firstLine(failure.Error()), Position: s.Position}}
		case len(same) == 0:
			open = []ownership.Blocker{{Name: ownership.NoDecision, Source: "slotgen", Position: s.Position}}
		}
		// The decision answers for the site, so it declines with it: over a
		// blocker of the ordinary graph, another instantiation or build.
		if s.Decision.Authorised() {
			for _, o := range append(s.obligations(), ownership.Obligation{Name: "holds_in_every_build", Blockers: open}) {
				if len(o.Blockers) > 0 {
					s.Decision.Decline(o)
				}
			}
		}
		if len(open) == 0 {
			continue
		}
		s.Eligible = nil
		for _, b := range open {
			if b.Name == "store_escape" && b.Position == s.Position {
				continue // the store itself, open because of the others
			}
			if !slices.ContainsFunc(s.Blockers, func(x Blocker) bool { return x.Code == b.Name }) {
				s.Blockers = append(s.Blockers, Blocker{Strategy: SlotReuse, Code: b.Name, Detail: where + describe(b)})
			}
		}
	}
	rep.Summary = Summary{}
	summarise(rep)
}

func describe(b ownership.Blocker) string {
	if b.Detail != "" {
		return b.Detail
	}
	return strings.TrimSuffix(b.Source+" at "+b.Position, " at ")
}

// AnalyseForRewrite is AnalyseWith for a rewrite whose result may also be
// compiled into the packages' tests: a store stays eligible only if it is
// eligible in every test build as well. Test files can read a slot, copy a
// container or start a goroutine that the package itself does not.
func AnalyseForRewrite(ctx *shared.Context, version string) *Report {
	rep := AnalyseWith(ctx, version)
	if rep.Summary.Eligible > 0 && hasTestFiles(ctx.Prog) {
		tests, err := analyseTests(ctx.Prog, version)
		require(rep, tests, err, "with test files: ")
	}
	return rep
}

func firstLine(s string) string { s, _, _ = strings.Cut(s, "\n"); return s }

// hasTestFiles reports whether a loaded package's directory has test files,
// whatever their build constraints say.
func hasTestFiles(prog *load.Program) bool {
	for _, p := range prog.Packages {
		if len(p.GoFiles) == 0 {
			return true
		}
		entries, err := os.ReadDir(filepath.Dir(p.GoFiles[0]))
		if err != nil {
			return true
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), "_test.go") {
				return true
			}
		}
	}
	return false
}

// analyseTests analyses the same packages as go test builds them: each package
// alone, each with its test files, and the external test packages. Types and
// containers of the variants share a key, so a reader in one counts for all.
func analyseTests(prog *load.Program, version string) (*Report, error) {
	opts := prog.Options
	opts.Tests = true
	loaded, err := load.Load(opts)
	if err != nil {
		return nil, err
	}
	// The generated main package only lists the test functions. They run one
	// after another unless one calls T.Parallel, which spawned looks for.
	tests := *loaded
	tests.Packages, tests.Roots = nil, nil
	for i, p := range loaded.Packages {
		if p.Name == "main" && strings.HasSuffix(p.ID, ".test") {
			continue
		}
		tests.Packages = append(tests.Packages, p)
		tests.Roots = append(tests.Roots, loaded.Roots[i])
	}
	ctx := shared.BuildDeclared(&tests)
	set := ownership.New(ctx)
	set.ClosedWorld = true
	rep := analyse(ctx, version)
	decide(ctx, set, rep)
	return rep, nil
}

// obligations are what this package answers for beyond the shared facts:
// order, ownership of the stored values, and the supported subset.
func (s *Site) obligations() []ownership.Obligation {
	out := []ownership.Obligation{{Name: ownership.OldValueDead, Proof: "slot_reader_order"}, {Name: ownership.OwnedStorage, Proof: "fresh_stores_only"}, {Name: "supported_slot"}}
	if len(s.order) > 0 {
		out[0].Proof, out[0].Blockers = "", slices.Clone(s.order)
	}
	for _, b := range s.Blockers {
		name := obligationOf[b.Code]
		if name == "" {
			name = "supported_slot"
		}
		i := slices.IndexFunc(out, func(o ownership.Obligation) bool { return o.Name == name })
		if i < 0 {
			i, out = len(out), append(out, ownership.Obligation{Name: name})
		}
		out[i].Proof = ""
		out[i].Blockers = append(out[i].Blockers, ownership.Blocker{Name: b.Code, Source: "slotgen", Position: s.Position})
	}
	return out
}

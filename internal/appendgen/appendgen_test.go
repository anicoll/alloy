package appendgen_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
)

func analyse(t *testing.T) (*appendgen.Report, map[string][]appendgen.Site) {
	t.Helper()
	wd, _ := os.Getwd()
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", "appendgen")
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(appendgen.Analyse(prog, "test"))
	if err != nil {
		t.Fatal(err)
	}
	var rep appendgen.Report
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatal(err)
	}
	by := map[string][]appendgen.Site{}
	for _, s := range rep.Sites {
		name := s.Function[strings.LastIndex(s.Function, ".")+1:]
		by[name] = append(by[name], s)
	}
	return &rep, by
}

func site(t *testing.T, by map[string][]appendgen.Site, fn string) appendgen.Site {
	t.Helper()
	if len(by[fn]) != 1 {
		t.Fatalf("%s: want exactly one append site, got %d", fn, len(by[fn]))
	}
	return by[fn][0]
}

func has(list []string, want string) bool {
	for _, x := range list {
		if x == want {
			return true
		}
	}
	return false
}

func eligible(s appendgen.Site, st appendgen.Strategy) bool {
	for _, x := range s.Eligible {
		if x == st {
			return true
		}
	}
	return false
}

func blockedBy(s appendgen.Site, st appendgen.Strategy, code string) bool {
	for _, b := range s.Blockers {
		if b.Strategy == st && b.Code == code {
			return true
		}
	}
	return false
}

// In-place and replacing appends are told apart from known lengths and
// capacities; anything else keeps both possibilities.
func TestClassifiesInPlaceReplacingAndUnknownGrowth(t *testing.T) {
	_, by := analyse(t)
	for fn, want := range map[string]appendgen.Class{
		"inPlaceKnown":  appendgen.AppendInPlace,
		"firstFromNil":  appendgen.AppendReplaces,
		"growBeyondCap": appendgen.AppendReplaces,
		"unknownLen":    appendgen.AppendMayReplace,
	} {
		if got := site(t, by, fn).Class; got != want {
			t.Errorf("%s: class %s, want %s", fn, got, want)
		}
	}
}

// An in-place append keeps the generation; a may-replace append represents
// both the new generation and every operand generation.
func TestGenerationsAreIndependentOfHeaders(t *testing.T) {
	rep, by := analyse(t)
	inPlace := site(t, by, "inPlaceKnown")
	if inPlace.Created != "" || len(inPlace.Result) != 1 || len(inPlace.Operand) != 1 || inPlace.Result[0] != inPlace.Operand[0] {
		t.Errorf("in-place append must keep its generation: %+v", inPlace)
	}
	repl := site(t, by, "firstFromNil")
	if repl.Created == "" || len(repl.Result) != 1 || repl.Result[0] != repl.Created {
		t.Errorf("replacing append must produce exactly its new generation: %+v", repl)
	}
	may := site(t, by, "unknownLen")
	if may.Created == "" || len(may.Result) != 2 || !has(may.Result, may.Created) || !has(may.Result, may.Operand[0]) {
		t.Errorf("may-replace must keep both the new and the operand generation: %+v", may)
	}
	for _, g := range rep.Generations {
		if g.Function == "" || g.ID == "" || g.Owner == "" {
			t.Errorf("incomplete generation %+v", g)
		}
	}
}

// A loop accumulator is one abstract generation whose Previous edge points
// at itself: unbounded dynamic generations, finite state.
func TestLoopCarriedGenerationIsWidened(t *testing.T) {
	rep, by := analyse(t)
	s := site(t, by, "loopAccumulate")
	if !s.InLoop || s.Created == "" {
		t.Fatalf("expected a loop append creating a generation: %+v", s)
	}
	var created *appendgen.Generation
	for i := range rep.Generations {
		if rep.Generations[i].ID == s.Created {
			created = &rep.Generations[i]
		}
	}
	if created == nil || !created.LoopCarried || !has(created.Previous, created.ID) {
		t.Fatalf("loop generation must be loop carried with a self edge: %+v", created)
	}
	if rep.Summary.LoopCarriedGens == 0 {
		t.Error("summary does not count loop-carried generations")
	}
	if !has(s.Facts, appendgen.GrowthUnknown) {
		t.Errorf("a loop append has no established growth bound: %v", s.Facts)
	}
}

// The documented positive candidate: the accumulator is consumed only by a
// non-retaining call.
func TestNonRetainingConsumerAllowsRetirementAndReuse(t *testing.T) {
	_, by := analyse(t)
	s := site(t, by, "loopAccumulate")
	if !has(s.Facts, appendgen.PreviousDead) || has(s.Facts, appendgen.ResultEscapes) {
		t.Fatalf("expected dead previous generation and a non-escaping result: %v", s.Facts)
	}
	if !eligible(s, appendgen.GenerationRetirement) || !eligible(s, appendgen.GrowthReuse) {
		t.Errorf("expected retirement and growth reuse to be eligible: %+v", s.Eligible)
	}
	// Preallocation needs a growth bound, which a loop does not establish.
	if eligible(s, appendgen.CapacityPreallocation) || !blockedBy(s, appendgen.CapacityPreallocation, appendgen.GrowthUnknown) {
		t.Errorf("preallocation must be blocked by an unknown growth bound: %+v", s)
	}
	if eligible(s, appendgen.BoundedRotation) {
		t.Error("bounded rotation is a research extension and must never be eligible")
	}
}

func TestEscapingResultBlocksReuseAndPreallocation(t *testing.T) {
	_, by := analyse(t)
	s := site(t, by, "resultReturned")
	if !has(s.Facts, appendgen.ResultEscapes) {
		t.Fatalf("returned result must be reported as escaping: %v", s.Facts)
	}
	// The returned value is the final generation, read on a path that never
	// reaches the next append: it is not an escape of the previous one.
	if has(s.Facts, appendgen.PreviousEscaped) || !has(s.Facts, appendgen.PreviousDead) {
		t.Errorf("a loop-exit return must not count as an earlier escape of the replaced storage: %v", s.Facts)
	}
	for _, st := range []appendgen.Strategy{appendgen.GrowthReuse, appendgen.CapacityPreallocation} {
		if eligible(s, st) || !blockedBy(s, st, appendgen.ResultEscapes) {
			t.Errorf("%s must be blocked by the escaping result: %+v", st, s)
		}
	}
}

// A surviving alias of the previous storage prevents retirement, whether it
// is read after the append or published before it.
func TestPreviousGenerationAliasesPreventRetirement(t *testing.T) {
	_, by := analyse(t)
	r := site(t, by, "retainedAlias")
	if !has(r.Facts, appendgen.PreviousRetained) || eligible(r, appendgen.GenerationRetirement) || len(r.SurvivingAliases) == 0 {
		t.Errorf("a reslice read after the append must be a surviving alias: %+v", r)
	}
	e := site(t, by, "escapedPrevious")
	if !has(e.Facts, appendgen.PreviousEscaped) || eligible(e, appendgen.GenerationRetirement) {
		t.Errorf("published previous storage must be reported as escaped: %+v", e)
	}
	c := site(t, by, "clipped")
	if !has(c.Facts, appendgen.PreviousRetained) || eligible(c, appendgen.GrowthReuse) {
		t.Errorf("the original header outlives a clipped append: %+v", c)
	}
	l := site(t, by, "loopRetained")
	if !has(l.Facts, appendgen.PreviousRetained) || !has(l.Facts, appendgen.OverlapUnknown) {
		t.Errorf("a header kept across iterations has unbounded overlap: %+v", l)
	}
}

// Capacity is observable behaviour: strategies that change it are blocked.
func TestObservableCapacityBlocksTransformations(t *testing.T) {
	_, by := analyse(t)
	s := site(t, by, "capObserved")
	if !has(s.Facts, appendgen.CapObservable) {
		t.Fatalf("cap() must be reported: %v", s.Facts)
	}
	for _, st := range []appendgen.Strategy{appendgen.GrowthReuse, appendgen.CapacityPreallocation} {
		if eligible(s, st) || !blockedBy(s, st, appendgen.CapObservable) {
			t.Errorf("%s must be blocked by observable capacity: %+v", st, s.Blockers)
		}
	}
}

// Evaluation order: reading the old header in an argument is a use before
// the append, so it must not make the previous generation look retained.
func TestArgumentReadBeforeAppendIsNotAlias(t *testing.T) {
	_, by := analyse(t)
	s := site(t, by, "argEvaluatedFirst")
	if has(s.Facts, appendgen.PreviousRetained) || !has(s.Facts, appendgen.PreviousDead) {
		t.Errorf("a read evaluated before the append must not retain it: %+v", s)
	}
}

// Storage the function did not allocate is never reclaimed or reused.
func TestBorrowedAndSharedStorageIsNotExclusive(t *testing.T) {
	_, by := analyse(t)
	b := site(t, by, "borrowed")
	if b.ResultOwner == "exclusive" || eligible(b, appendgen.GrowthReuse) || eligible(b, appendgen.GenerationRetirement) {
		t.Errorf("a caller's slice must not be treated as exclusively owned: %+v", b)
	}
	// A closure-shared variable is not analysed through its cell.
	for _, s := range by["captured$1"] {
		if eligible(s, appendgen.GrowthReuse) || eligible(s, appendgen.GenerationRetirement) {
			t.Errorf("a captured slice must not be eligible: %+v", s)
		}
	}
}

// Overlapping source and destination (append(x, x...) and a shifted copy
// within one array) must be recognised so no strategy reuses the storage
// the append is reading from.
func TestOverlappingAppendIsRecognised(t *testing.T) {
	_, by := analyse(t)
	for _, fn := range []string{"selfAppend", "shiftAppend"} {
		s := site(t, by, fn)
		if !has(s.Facts, appendgen.SourceOverlaps) {
			t.Errorf("%s: overlap not reported: %v", fn, s.Facts)
		}
		if eligible(s, appendgen.GrowthReuse) || eligible(s, appendgen.CapacityPreallocation) {
			t.Errorf("%s: reuse or preallocation of overlapping storage is unsafe: %+v", fn, s.Eligible)
		}
	}
}

// An append that never grows has nothing to preallocate, reuse or retire.
func TestInPlaceAppendHasNothingToOptimise(t *testing.T) {
	_, by := analyse(t)
	s := site(t, by, "inPlaceKnown")
	if len(s.Eligible) != 0 {
		t.Errorf("an in-place append must not be offered a growth strategy: %v", s.Eligible)
	}
	for _, st := range []appendgen.Strategy{appendgen.GenerationRetirement, appendgen.GrowthReuse, appendgen.CapacityPreallocation} {
		if !blockedBy(s, st, "append_in_place") {
			t.Errorf("%s must report append_in_place: %+v", st, s.Blockers)
		}
	}
}

// The report is stable: analysing twice gives identical output, and every
// generation a site names exists in the report.
func TestReportIsDeterministicAndSelfConsistent(t *testing.T) {
	a, _ := analyse(t)
	b, _ := analyse(t)
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Fatal("the report differs between runs")
	}
	known := map[string]bool{}
	for _, g := range a.Generations {
		known[g.ID] = true
		for _, p := range g.Previous {
			if !known[p] && !strings.HasPrefix(p, g.ID[:strings.Index(g.ID, "#")]) {
				t.Errorf("generation %s names a previous generation from another function: %s", g.ID, p)
			}
		}
	}
	for _, s := range a.Sites {
		for _, id := range append(append([]string{}, s.Operand...), s.Result...) {
			if !known[id] {
				t.Errorf("site %s names an unknown generation %s", s.ID, id)
			}
		}
	}
}

// string(b) copies the bytes: converting the grown slice does not make its
// storage escape, so the accumulator stays eligible for reuse.
func TestStringConversionCopiesAndDoesNotEscape(t *testing.T) {
	_, by := analyse(t)
	s := site(t, by, "stringified")
	if has(s.Facts, appendgen.ResultEscapes) || !eligible(s, appendgen.GrowthReuse) {
		t.Errorf("a copying conversion must not count as an escape: %+v", s)
	}
}

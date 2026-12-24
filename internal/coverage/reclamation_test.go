package coverage_test

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	analysispkg "github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/contract"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/slotgen"
)

func loadSource(t *testing.T, src string) *load.Program {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module probe\n\ngo 1.27\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

func reclamationSite(t *testing.T, rc *coverage.Reclamation, fn string) []coverage.ReclamationSite {
	t.Helper()
	var out []coverage.ReclamationSite
	for _, s := range rc.Sites {
		if strings.HasSuffix(s.Function, "."+fn) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		t.Fatalf("no site in %s", fn)
	}
	return out
}

// Issue #128: one primary class per heap site, so the primary rows add up to
// the baseline; secondary opportunities may overlap; nothing authorises
// reclamation; and the ownership classes of the fixture land where the
// analyser's evidence puts them.
func TestReclamationClassifiesEachHeapSiteOnce(t *testing.T) {
	t.Parallel()
	prog, _ := loadFixture(t, "reclamation128")
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
	if err != nil {
		t.Fatal(err)
	}
	rc := rep.Reclamation
	if rc == nil || rc.WeightedBy != "sites" {
		t.Fatalf("want a site-weighted reclamation report, got %+v", rc)
	}
	var sum int
	for _, c := range rc.Primary {
		sum += c.Weight.Sites
	}
	if sum != rc.Baseline.Sites || rc.Baseline.Sites+rc.OutsideHeap.Sites != rep.StaticSites {
		t.Fatalf("primary classes add to %d, baseline %d, outside %d, sites %d", sum, rc.Baseline.Sites, rc.OutsideHeap.Sites, rep.StaticSites)
	}
	for _, s := range rc.Sites {
		if s.AuthorisesReclamation {
			t.Errorf("%s: a feasibility class never authorises reclamation", s.Position)
		}
		if s.Primary == coverage.ReclaimUnresolved && s.PrimaryBlocker == "" {
			t.Errorf("%s: an unresolved lifetime names its primary blocker", s.Position)
		}
		if s.Primary == coverage.ReclaimUnresolved && s.Evidence != coverage.EvidenceNone {
			t.Errorf("%s: unresolved with evidence %s", s.Position, s.Evidence)
		}
	}
	if s := reclamationSite(t, rc, "Confined")[0]; s.Primary != coverage.ReclaimUniqueOwner || s.CandidateReleases == 0 {
		t.Errorf("function-confined buffer: %+v", s)
	}
	if s := reclamationSite(t, rc, "Loop")[0]; s.Primary != coverage.ReclaimReusableStorage {
		t.Errorf("loop-local temporary: %+v", s)
	}
	// Storage handed to shared state or a channel has no static lifetime.
	// Pointer-free, it is a candidate for runtime bookkeeping; the analyser's
	// own echo of the blocker under a coarser category must not hide that.
	for _, fn := range []string{"Persist", "Send"} {
		s := reclamationSite(t, rc, fn)[0]
		if s.Primary != coverage.ReclaimRuntimeBookkeeping || s.Evidence != coverage.EvidenceNone || s.RetirementBoundary != "" {
			t.Errorf("%s: want a runtime-assisted opportunity without a static lifetime: %+v", fn, s)
		}
	}
	if s := reclamationSite(t, rc, "Create")[0]; s.Primary != coverage.ReclaimUnresolved {
		t.Errorf("a retained pointer-containing object stays unresolved: %+v", s)
	}
	for _, s := range reclamationSite(t, rc, "Cycle") {
		if s.Primary == coverage.ReclaimRuntimeBookkeeping || (s.PointerFree != nil && *s.PointerFree) {
			t.Errorf("a cyclic pointer-containing node is never a reference-counting opportunity: %+v", s)
		}
	}
	// Every site without an established lifetime has exactly one primary blocker.
	var blocked, open int
	for _, b := range rc.Blockers {
		blocked += b.Weight.Sites
	}
	for _, c := range rc.Primary {
		switch c.Class {
		case coverage.ReclaimUnresolved, coverage.ReclaimRuntimeBookkeeping, coverage.ReclaimImplicit:
			open += c.Weight.Sites
		}
	}
	if blocked != open {
		t.Errorf("primary blockers cover %d sites, %d have no established lifetime", blocked, open)
	}
	// Strategies nest: B contains A, C contains B; E is a program verdict.
	byID := map[string]coverage.Strategy{}
	for _, s := range rc.Strategies {
		byID[s.ID] = s
	}
	if !(byID["A"].Weight.Sites <= byID["B"].Weight.Sites && byID["B"].Weight.Sites <= byID["C"].Weight.Sites) {
		t.Errorf("strategies must nest: %+v", rc.Strategies)
	}
	if e := byID["E"]; e.Applicable == nil || *e.Applicable {
		t.Errorf("a program with unresolved lifetimes cannot be strictly GC-free: %+v", e)
	}
}

// A program is only called GC-free on a complete account of it: this one has
// a single confined buffer and an implicit allocation the default report
// cannot settle.
func TestReclamationStrictVerdictNeedsACompleteAccount(t *testing.T) {
	t.Parallel()
	prog := loadSource(t, `package main

var total int

func use(b []byte) { total += int(b[0]) }

func main() {
	b := make([]byte, 8)
	b[0] = 1
	use(b)
	s := ""
	for i := 0; i < 3; i++ {
		s += "x"
	}
	println(total, len(s))
}
`)
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
	if err != nil {
		t.Fatal(err)
	}
	rc := rep.Reclamation
	if rc.UnverifiedImplicitSites == 0 {
		t.Fatal("the string concatenation has no compiler verdict and must be reported as unaccounted for")
	}
	for _, s := range rc.Strategies {
		if s.ID == "E" && (s.Applicable == nil || *s.Applicable || len(s.Unestablished) == 0) {
			t.Errorf("strategy E claims a verdict without a complete account: %+v", s)
		}
	}
}

// A site rewritten only under a trusted contract stays conditional.
func TestReclamationTransformedConditionalStaysConditional(t *testing.T) {
	t.Parallel()
	prog := loadSource(t, `package main

import "bytes"

func main() {
	var out bytes.Buffer
	for i := 0; i < 4; i++ {
		b := make([]byte, 8+i)
		b[0] = byte(i)
		out.Write(b)
	}
	println(out.Len())
}
`)
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true, Transform: true, TrustIOContract: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.SitesByCategory[coverage.CategoryTransformed] == 0 {
		t.Fatal("the buffer is not rewritten, so this tests nothing")
	}
	for _, s := range rep.Reclamation.Sites {
		if strings.HasSuffix(s.Function, ".main") && s.Primary == coverage.ReclaimReusableStorage {
			t.Errorf("contract-dependent reuse counted as unconditional: %+v", s)
		}
	}
	for _, s := range rep.Reclamation.Strategies {
		if s.ID == "A" && s.Weight.Sites != 0 {
			t.Errorf("strategy A counts unconditional conclusions only: %+v", s)
		}
	}
}

// With a profile, unmatched cost stays in the denominator as its own row.
func TestReclamationKeepsUnmatchedCostInTheBaseline(t *testing.T) {
	t.Parallel()
	prog, analysis := loadFixture(t, "reclamation128")
	var spec []sampleSpec
	for _, s := range analysis.Sites {
		if strings.HasSuffix(s.Function, ".Confined") {
			spec = append(spec, sampleForSite(t, s, 4, 400))
		}
	}
	spec = append(spec, sampleSpec{function: "example.com/elsewhere.Missing", file: "missing.go", line: 9, objects: 1, bytes: 60},
		sampleSpec{function: "reflect.unsafe_New", file: "malloc.go", line: 1, objects: 1, bytes: 30},
		sampleSpec{function: "runtime.malg", file: "proc.go", line: 1, objects: 1, bytes: 10})
	// EscapePath "auto": the compiler says the variable-length make does not
	// escape, yet its profiled bytes are heap work and stay in the baseline.
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true, ProfilePath: writeProfile(t, spec), EscapePath: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	rc := rep.Reclamation
	if rc.WeightedBy != "bytes" || rc.Baseline.Bytes != rep.Profile.AllocBytes {
		t.Fatalf("baseline bytes %d, profile %d (%s)", rc.Baseline.Bytes, rep.Profile.AllocBytes, rc.WeightedBy)
	}
	var unmatched, owner coverage.ClassWeight
	for _, c := range rc.Primary {
		switch c.Class {
		case coverage.ReclaimUnmatched:
			unmatched = c
		case coverage.ReclaimUniqueOwner:
			owner = c
		}
	}
	if unmatched.Weight.Bytes != 100 || owner.Weight.Bytes != 400 || owner.Share != 0.8 {
		t.Fatalf("unmatched %+v, unique owner %+v", unmatched, owner)
	}
	causes := map[string]int64{}
	for _, c := range rc.Unattributed {
		causes[c.Class] = c.Weight.Bytes
	}
	if causes["reflection_created_storage"] != 30 || causes["runtime_internal_allocation"] != 10 || causes["outside_analysis_scope"] != 60 {
		t.Fatalf("unmatched cost by cause: %v", causes)
	}
	if rc.CandidateRetirement.Bytes != 400 || rc.CandidateRetirementConditional.Bytes != 0 {
		t.Fatalf("candidate retirement %+v / %+v", rc.CandidateRetirement, rc.CandidateRetirementConditional)
	}
}

// README's ownership table, row by row: what the report says for each shape of
// issue #128 section 3, including the ones it does not follow. A changed row
// here means the table must change too.
func TestReclamationOwnershipShapes(t *testing.T) {
	t.Parallel()
	const none = ""
	type row struct{ fn, primary, boundary, blocker, owes string }
	for fixture, rows := range map[string][]row{
		"reclamation128": {
			{"Confined", coverage.ReclaimUniqueOwner, "release_point", none, "panic_cleanup"},
			{"Loop", coverage.ReclaimReusableStorage, "iteration_end", none, "transformation_backend_checks"},
			// stored: package variable, map, cache slot
			{"Persist", coverage.ReclaimRuntimeBookkeeping, none, "shared_mutable_state", "no_blockers"},
			{"Insert", coverage.ReclaimRuntimeBookkeeping, none, "shared_mutable_state", "no_blockers"},
			{"Replace", coverage.ReclaimRuntimeBookkeeping, none, "shared_mutable_state", "no_blockers"},
			{"ReplaceUser", coverage.ReclaimUnresolved, none, "shared_mutable_state", "no_blockers"},
			{"Send", coverage.ReclaimRuntimeBookkeeping, none, "channel_ownership_unknown", "channel_transfer_proof"},
			{"Cycle", coverage.ReclaimUnresolved, none, "shared_mutable_state", "no_blockers"},
			// the recognised join, in a program that adds to another group
			{"Borrow", coverage.ReclaimRuntimeBookkeeping, none, "unjoined_goroutine", "terminal_release_point"},
		},
		"reclamation128_classes": {
			{"Borrow", coverage.ReclaimBoundedBorrow, "release_point", none, "panic_cleanup"},
			{"mk", coverage.ReclaimTransferred, "release_point", none, "panic_cleanup"},
			{"Transfer", coverage.ReclaimTransferred, "release_point", none, coverage.ObligationBorrowerCompletion},
			{"parse", coverage.ReclaimUnresolved, none, "unresolved_pointer_alias", "terminal_release_point"},
		},
		// Bounded shared borrowing. The issue's own example is not recognised.
		"reclamation128_borrow/issue":       {{"Owner", coverage.ReclaimRuntimeBookkeeping, none, "unjoined_goroutine", "no_blockers"}},
		"reclamation128_borrow/capture_two": {{"Owner", coverage.ReclaimUnresolved, none, "unjoined_goroutine", "no_parent_alias_after_spawn"}},
		"reclamation128_borrow/args_two":    {{"Owner", coverage.ReclaimUnresolved, none, "unjoined_goroutine", "unique_spawn_transfer"}},
		"reclamation128_borrow/capture_one": {{"Owner", coverage.ReclaimTransferred, "release_point", none, coverage.ObligationBorrowerCompletion}},
		"reclamation128_borrow/read_after":  {{"Owner", coverage.ReclaimUniqueOwner, "release_point", none, "panic_cleanup"}},
	} {
		prog, _ := loadFixture(t, fixture)
		rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range rows {
			var s coverage.ReclamationSite
			for _, c := range reclamationSite(t, rep.Reclamation, want.fn) {
				// the data, not a captured variable's cell or the group
				if c.Primary != coverage.ReclaimStackEligible {
					s = c
					break
				}
			}
			if s.Primary != want.primary || s.RetirementBoundary != want.boundary || s.PrimaryBlocker != want.blocker {
				t.Errorf("%s %s: got %s/%q/%q, want %s/%q/%q", fixture, want.fn, s.Primary, s.RetirementBoundary, s.PrimaryBlocker, want.primary, want.boundary, want.blocker)
			}
			if !slices.Contains(s.Obligations, want.owes) {
				t.Errorf("%s %s: obligations %v do not list %s", fixture, want.fn, s.Obligations, want.owes)
			}
		}
		for _, s := range rep.Reclamation.Sites {
			if strings.HasSuffix(s.Function, ".Header") {
				t.Errorf("a borrowed slice header is not an allocation: %+v", s)
			}
		}
	}
}

func buildReclamation(t *testing.T, src string, opts coverage.Options) *coverage.Reclamation {
	t.Helper()
	opts.Reclamation = true
	rep, err := coverage.BuildWithOptions(loadSource(t, src), "test", opts)
	if err != nil {
		t.Fatal(err)
	}
	return rep.Reclamation
}

func classBytes(rows []coverage.ClassWeight, class string) int64 {
	for _, c := range rows {
		if c.Class == class {
			return c.Weight.Bytes
		}
	}
	return 0
}

func strategy(t *testing.T, rc *coverage.Reclamation, id string) coverage.Strategy {
	t.Helper()
	for _, s := range rc.Strategies {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no strategy %s", id)
	return coverage.Strategy{}
}

// A list that grows in an endless loop is never released, so it is no
// candidate at all; a region whose bound is merely unproven is one, but its
// evidence says incomplete and it is in no unconditional total.
func TestReclamationRegionsAreNotUnconditional(t *testing.T) {
	t.Parallel()
	rc := buildReclamation(t, `package main

type node struct {
	next *node
	v    int
}

var tot int

func spin() {
	var head *node
	for {
		head = &node{next: head, v: 1}
		tot += head.v
	}
}

func cells(n int) {
	for i := 0; i < n; i++ {
		x := new(int)
		*x = i
		tot += *x
	}
}

func main() {
	cells(3)
	spin()
}
`, coverage.Options{})
	c := reclamationSite(t, rc, "cells")[0]
	if c.Primary != coverage.ReclaimRegion || c.Evidence != coverage.EvidenceIncomplete || rc.CandidateRetirementIncomplete.Sites != 1 {
		t.Errorf("region without an established bound: %s/%s, incomplete total %+v", c.Primary, c.Evidence, rc.CandidateRetirementIncomplete)
	}
	s := reclamationSite(t, rc, "spin")[0]
	if s.Primary != coverage.ReclaimUnresolved || s.Evidence != coverage.EvidenceNone || s.RetirementBoundary != "" || s.PrimaryBlocker != "unresolved_pointer_alias" {
		t.Errorf("endless list: %+v", s)
	}
	for _, o := range []string{"bounded_lifetime", "traversal_termination"} {
		if !slices.Contains(s.Obligations, o) {
			t.Errorf("endless list does not owe %s: %v", o, s.Obligations)
		}
	}
	if rc.CandidateRetirement.Sites != 0 {
		t.Errorf("a region counts as unconditional retirement: %+v", rc.CandidateRetirement)
	}
}

const summarySource = `package main

import "bytes"

var hits int

func Eq(n int, want []byte) {
	for i := 0; i < n; i++ {
		b := make([]byte, 8+i)
		b[0] = byte(i)
		if bytes.Equal(b, want) {
			hits++
		}
	}
}

func Idx(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, 8+i)
		b[0] = byte(i)
		hits += bytes.IndexByte(b, 1)
	}
}

func Lang(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, 8+i)
		b[0] = byte(i)
		hits += len(b)
	}
}

func use(p []byte) int { return int(p[0]) }

func Src(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, 8+i)
		b[0] = byte(i)
		hits += use(b)
	}
}

func main() {
	Eq(2, nil)
	Idx(2)
	Lang(2)
	Src(2)
	println(hits)
}
`

// A lifetime that rests on a hand-written library summary is conditional and
// names it, with and without -contracts=builtin. One the analysis inferred
// from source, or that the language fixes, is not.
func TestReclamationLibrarySummariesAreConditional(t *testing.T) {
	t.Parallel()
	for _, builtin := range []bool{false, true} {
		prog := loadSource(t, summarySource)
		if builtin {
			prog.Contracts = contract.Builtin()
		}
		rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
		if err != nil {
			t.Fatal(err)
		}
		for fn, callee := range map[string]string{"Eq": "bytes.Equal", "Idx": "bytes.IndexByte"} {
			s := reclamationSite(t, rep.Reclamation, fn)[0]
			if s.Primary != coverage.ReclaimConditional || s.Evidence != coverage.EvidenceConditional {
				t.Errorf("builtin=%v %s: got %s/%s, want conditional", builtin, fn, s.Primary, s.Evidence)
			}
			if !strings.Contains(strings.Join(s.Assumptions, "\n"), callee) {
				t.Errorf("builtin=%v %s: assumptions %q do not name %s", builtin, fn, s.Assumptions, callee)
			}
			if !slices.Contains(s.Obligations, coverage.ObligationNoRetention) {
				t.Errorf("builtin=%v %s: obligations %v", builtin, fn, s.Obligations)
			}
		}
		for _, fn := range []string{"Lang", "Src"} {
			s := reclamationSite(t, rep.Reclamation, fn)[0]
			if s.Primary != coverage.ReclaimReusableStorage || s.Evidence != coverage.EvidenceStatic || len(s.Assumptions) != 0 {
				t.Errorf("builtin=%v %s: want an unconditional lifetime: %+v", builtin, fn, s)
			}
		}
	}
}

// Every site has a lifetime, every byte is matched, and the program still
// does not qualify: the lifetimes themselves owe obligations.
func TestReclamationStrictVerdictCountsObligations(t *testing.T) {
	t.Parallel()
	prog := loadSource(t, `package main

var total int

func use(p []byte) { total += int(p[0]) }

func work(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, 100+i)
		b[0] = 1
		use(b)
	}
}

func main() {
	work(3)
	println(total)
}
`)
	prog.Scope = load.Scope{Mode: load.ScopeAll}
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true, EscapePath: "auto",
		ProfilePath: writeProfile(t, []sampleSpec{{function: "probe.work", file: "main.go", line: 9, objects: 3, bytes: 336}})})
	if err != nil {
		t.Fatal(err)
	}
	rc := rep.Reclamation
	if got := classBytes(rc.Primary, coverage.ReclaimReusableStorage); got != 336 || rc.Baseline.Bytes != 336 {
		t.Fatalf("the buffer must be the whole baseline, got %d of %d", got, rc.Baseline.Bytes)
	}
	e := strategy(t, rc, "E")
	if *e.Applicable || e.Weight.Bytes != 0 || !strings.Contains(strings.Join(e.Unestablished, "\n"), "outstanding obligations") {
		t.Errorf("strict verdict ignores the outstanding obligations: applicable=%v %+v", *e.Applicable, e)
	}
}

// The advice in a gap must be something the user has not already done.
func TestReclamationGapDoesNotAdviseTheFlagInUse(t *testing.T) {
	t.Parallel()
	src := `package main

func main() {
	s := ""
	for i := 0; i < 3; i++ {
		s += "x"
	}
	println(len(s))
}
`
	gap := func(opts coverage.Options) string {
		for _, g := range strategy(t, buildReclamation(t, src, opts), "E").Unestablished {
			if strings.HasPrefix(g, "implicit operations") {
				return g
			}
		}
		return ""
	}
	if g := gap(coverage.Options{}); !strings.Contains(g, "use -escape=auto") {
		t.Errorf("without diagnostics: %q", g)
	}
	diags := filepath.Join(t.TempDir(), "none.txt")
	if err := os.WriteFile(diags, []byte("main.go:3:6: can inline main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if g := gap(coverage.Options{EscapePath: diags}); g == "" || strings.Contains(g, "use -escape=auto") {
		t.Errorf("with diagnostics: %q", g)
	}
}

// Elimination, the compiler's stack placement and a guess from SSA are three
// things, and only the compiler's word takes a site out of the baseline.
func TestReclamationPlacementIsTheCompilers(t *testing.T) {
	t.Parallel()
	src := `package main

var tot int

//go:noinline
func use(p []byte) { tot += len(p) }

func Variable(n int) {
	b := make([]byte, n)
	use(b)
}

func Constant() {
	b := make([]byte, 64)
	use(b)
}

func Large(n int) {
	var big [1 << 20]int
	big[n] = 1
	tot += big[n+1]
}

func Local(n int) {
	var arr [8]int
	arr[n&7] = 1
	tot += arr[n&3]
}

func Append(n int) {
	xs := append([]int(nil), n, n)
	tot += len(xs)
}

func main() {
	Variable(100)
	Constant()
	Large(1)
	Local(1)
	Append(1)
	println(tot)
}
`
	for _, c := range []struct{ fn, escape, primary, placement string }{
		{"Variable", "", coverage.ReclaimUniqueOwner, coverage.PlacementUnknown},
		// "does not escape", yet on the heap above a small size
		{"Variable", "auto", coverage.ReclaimUniqueOwner, coverage.PlacementUnknown},
		{"Constant", "", coverage.ReclaimUniqueOwner, coverage.PlacementUnknown},
		{"Constant", "auto", coverage.ReclaimCompilerStack, coverage.PlacementCompilerStack},
		// a local to SSA, moved to the heap by the compiler
		{"Large", "", coverage.ReclaimStackEligible, coverage.PlacementSSAGuess},
		{"Large", "auto", coverage.ReclaimUniqueOwner, coverage.PlacementCompilerHeap},
		{"Local", "", coverage.ReclaimStackEligible, coverage.PlacementSSAGuess},
		{"Local", "auto", coverage.ReclaimCompilerStack, coverage.PlacementCompilerStack},
		{"Append", "", coverage.ReclaimEliminated, coverage.PlacementEliminated},
		{"Append", "auto", coverage.ReclaimEliminated, coverage.PlacementEliminated},
	} {
		rc := buildReclamation(t, src, coverage.Options{EscapePath: c.escape})
		s := reclamationSite(t, rc, c.fn)[0]
		if s.Primary != c.primary || s.Placement != c.placement {
			t.Errorf("%s with -escape=%q: got %s (%s), want %s (%s)", c.fn, c.escape, s.Primary, s.Placement, c.primary, c.placement)
		}
		if s.Primary == coverage.ReclaimStackEligible && (s.Evidence != coverage.EvidenceSSAGuess || s.RetirementBoundary != "") {
			t.Errorf("%s: a guess about placement is not a lifetime: %+v", c.fn, s)
		}
		outside := 0
		for _, o := range rc.OutsideHeapClasses {
			outside += o.Weight.Sites
		}
		if outside != rc.OutsideHeap.Sites {
			t.Errorf("outside classes add to %d, total %d", outside, rc.OutsideHeap.Sites)
		}
	}
}

// Several allocations on one line. The compiler's word on that very operation
// drops a candidate; what is left shares the bytes only when it agrees.
func TestReclamationAmbiguousLines(t *testing.T) {
	t.Parallel()
	const src = `package main

import "sync"

var (
	tot  int
	sink []any
	keep []byte
)

//go:noinline
func logv(args ...any) { sink = append(sink, args[0], args[1]) }

func use(p []byte) { tot += int(p[0]) }

func Boxes(n int, f float64) {
	logv(n, f)
}

func Captured(n int) {
	data := make([]byte, n)
	data[0] = 1
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		use(data)
	}()
	wg.Wait()
}

func Same(n int) {
	a, b := make([]byte, n), make([]byte, n+1)
	a[0], b[0] = 1, 1
	use(a)
	use(b)
}

func Mixed(n int) {
	a, b := make([]byte, n), make([]byte, n+1)
	a[0], b[0] = 1, 1
	use(a)
	keep = b
}

func main() {
	Boxes(1000, 2.5)
	Captured(8)
	Same(8)
	Mixed(8)
	println(tot, len(sink), len(keep))
}
`
	for _, c := range []struct {
		name          string
		line          int
		escape, class string // class the 100 bytes must land in
		stays         bool   // the site stays ambiguous
	}{
		{"Boxes", 17, "auto", coverage.ReclaimImplicit, true},
		{"Boxes", 17, "", coverage.ReclaimUnmatched, true}, // the argument array may have made them
		{"Captured", 21, "auto", coverage.ReclaimTransferred, false},
		{"Captured", 21, "", coverage.ReclaimUnmatched, true},
		{"Same", 33, "", coverage.ReclaimUniqueOwner, true},
		{"Mixed", 40, "", coverage.ReclaimUnmatched, true},
	} {
		rc := buildReclamation(t, src, coverage.Options{EscapePath: c.escape,
			ProfilePath: writeProfile(t, []sampleSpec{{function: "probe." + c.name, file: "main.go", line: c.line, objects: 2, bytes: 100}})})
		if got := classBytes(rc.Primary, c.class); got != 100 || rc.Baseline.Bytes != 100 {
			t.Errorf("%s -escape=%q: %s has %d of %d bytes: %+v", c.name, c.escape, c.class, got, rc.Baseline.Bytes, rc.AmbiguousLines)
		}
		if len(rc.AmbiguousLines) != 1 {
			t.Fatalf("%s: ambiguous lines %+v", c.name, rc.AmbiguousLines)
		}
		var owned int64
		for _, s := range rc.Sites {
			owned += s.Bytes
		}
		if c.stays != (owned == 0) {
			t.Errorf("%s -escape=%q: %d bytes claimed by a site, ambiguous must stay %v", c.name, c.escape, owned, c.stays)
		}
		known := c.stays && c.class != coverage.ReclaimUnmatched
		if known != (rc.AmbiguousClassKnown.Bytes == 100) || c.stays == (rc.AmbiguousResolved.Bytes == 100) {
			t.Errorf("%s -escape=%q: class known %+v, resolved %+v", c.name, c.escape, rc.AmbiguousClassKnown, rc.AmbiguousResolved)
		}
		if c.name == "Captured" && c.escape == "auto" {
			for _, s := range reclamationSite(t, rc, "Captured") {
				if strings.HasSuffix(s.Position, ":21:2") && s.Primary != coverage.ReclaimCompilerStack {
					t.Errorf("the captured variable is no second allocation: %+v", s)
				}
			}
		}
	}
}

// A goroutine that blocks before it uses its buffer never reaches the release
// point inside it, so completion is owed. The bounded model evaluates this
// plan, which makes the independently evaluated total non-zero.
func TestReclamationSpawnedReleaseOwesCompletion(t *testing.T) {
	t.Parallel()
	rc := buildReclamation(t, `package main

var tot int

func Blocks(n int, gate chan int) {
	data := make([]byte, n)
	data[0] = 1
	go func(p []byte, gate chan int) {
		<-gate
		tot += int(p[0])
	}(data, gate)
}

func Direct(n int) {
	data := make([]byte, n)
	data[0] = 1
	tot += int(data[0])
}

func main() {
	Blocks(8, make(chan int))
	Direct(8)
	println(tot)
}
`, coverage.Options{})
	s := reclamationSite(t, rc, "Blocks")[0]
	if s.CandidateReleases != 1 || !slices.Contains(s.Obligations, coverage.ObligationBorrowerCompletion) {
		t.Errorf("release inside a goroutine owes no completion: %+v", s)
	}
	if d := reclamationSite(t, rc, "Direct")[0]; slices.Contains(d.Obligations, coverage.ObligationBorrowerCompletion) {
		t.Errorf("nothing is spawned here: %+v", d)
	}
	checked := 0
	for _, s := range rc.Sites {
		if s.Evidence == coverage.EvidenceModelChecked {
			checked++
		}
	}
	if s.Evidence != coverage.EvidenceModelChecked || rc.IndependentlyEvaluated.Sites != checked || checked == 0 {
		t.Errorf("independently evaluated %+v, %d model-checked sites, Blocks %s", rc.IndependentlyEvaluated, checked, s.Evidence)
	}
}

// Blockers and obligations are ranked by the bytes they cost.
func TestReclamationRanksByBytes(t *testing.T) {
	t.Parallel()
	prog, analysis := loadFixture(t, "reclamation128")
	cost := map[string]int64{"Send": 700, "Create": 300, "Confined": 50, "Cycle": 20}
	var spec []sampleSpec
	for _, s := range analysis.Sites {
		if b := cost[s.Function[strings.LastIndex(s.Function, ".")+1:]]; b > 0 {
			spec = append(spec, sampleForSite(t, s, 1, b))
		}
	}
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true, ProfilePath: writeProfile(t, spec)})
	if err != nil {
		t.Fatal(err)
	}
	rc := rep.Reclamation
	if len(rc.Blockers) < 3 || rc.Blockers[0].Class != "channel_ownership_unknown" || rc.Blockers[1].Class != "shared_mutable_state" {
		t.Errorf("most expensive blocker first: %+v", rc.Blockers)
	}
	for name, rows := range map[string][]coverage.ClassWeight{"blockers": rc.Blockers, "contributing": rc.ContributingCodes, "obligations": rc.Obligations} {
		if len(rows) < 3 || !slices.IsSortedFunc(rows, func(a, b coverage.ClassWeight) int { return cmp.Compare(b.Weight.Bytes, a.Weight.Bytes) }) {
			t.Errorf("%s are not ranked by bytes: %+v", name, rows)
		}
	}
}

// Programs of issue #171: the iteration analysis accepts the allocation and
// only the shared ownership decision declines it. The report must say what is
// open, and every profiled byte must stay in the baseline under that cause.
func TestReclamationObeysTheSharedOwnershipDecision(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ program, position, source, blocker, group string }{
		{"typed_self_reference", "main.go:18:12", "stored_in_followed_memory", "unresolved_pointer_alias", coverage.GroupPrecision},
		{"typed_child_parent", "main.go:21:12", "stored_in_followed_memory", "unresolved_pointer_alias", coverage.GroupPrecision},
		{"typed_generic_iface", "main.go:17:15", "instantiation_not_analysed", "unknown_interface_target", coverage.GroupPrecision},
		{"bytes_generic_iface", "main.go:12:12", "instantiation_not_analysed", "unknown_interface_target", coverage.GroupPrecision},
		{"regions_generic_iface", "main.go:12:12", "instantiation_not_analysed", "unknown_interface_target", coverage.GroupPrecision},
		{"bytes_generic_test", "main.go:10:12", "test_files_not_analysed", "outside_analysis_scope", coverage.GroupDependency},
	} {
		prog, analysis := loadFixture(t, "ownership171/"+c.program)
		i := slices.IndexFunc(analysis.Sites, func(s lifetime.SiteReport) bool { return strings.HasSuffix(s.Position, "/"+c.position) })
		if i < 0 {
			t.Fatalf("%s: no site at %s", c.program, c.position)
		}
		site := analysis.Sites[i]
		if site.Decision != lifetime.DecisionIterationCandidate {
			t.Fatalf("%s: the older analysis does not accept the site (%s), so this tests nothing", c.program, site.Decision)
		}
		opts := coverage.Options{Reclamation: true, Transform: true,
			ProfilePath: writeProfile(t, []sampleSpec{sampleForSite(t, site, 4, 400), {function: "runtime.malg", file: "proc.go", line: 1, objects: 1, bytes: 10}})}
		// The command's report also lists the instances that run only through an
		// interface. The line's bytes may then be any instance's, but the answer
		// for this one is the same.
		wide, err := coverage.BuildWithOptions(prog, "test", opts)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(wide.Reclamation.Sites, func(s coverage.ReclamationSite) bool {
			return s.AllocationID == site.ID && s.Primary == coverage.ReclaimUnresolved && s.Evidence == coverage.EvidenceNone &&
				len(s.Blockers) == 1 && s.Blockers[0].Code == c.blocker && s.Blockers[0].Source == c.source
		}) {
			t.Errorf("%s: the command's report has no unresolved site with blocker %s", c.program, c.blocker)
		}
		if rc := wide.Reclamation; rc.CandidateRetirement.Bytes+rc.CandidateRetirementConditional.Bytes+rc.CandidateRetirementIncomplete.Bytes != 0 {
			t.Errorf("%s: the command's report claims a lifetime", c.program)
		}
		rep, err := coverage.BuildWithOptionsCtx(analysispkg.Build(prog), "test", opts)
		if err != nil {
			t.Fatal(err)
		}
		rc := rep.Reclamation
		var s coverage.ReclamationSite
		for _, x := range rc.Sites {
			if x.AllocationID == site.ID {
				s = x
			}
		}
		if s.Bytes != 400 || s.Primary != coverage.ReclaimUnresolved || s.Evidence != coverage.EvidenceNone || s.RetirementBoundary != "" || strings.HasPrefix(s.GCClass, "short") {
			t.Errorf("%s: want an unresolved site with 400 bytes: %+v", c.program, s)
		}
		if want := (coverage.Blocker{Code: c.blocker, Group: c.group, Source: c.source}); len(s.Blockers) != 1 || s.Blockers[0] != want {
			t.Errorf("%s: blockers %+v, want %+v", c.program, s.Blockers, want)
		}
		total := func(rows []coverage.ClassWeight) (n int64) {
			for _, r := range rows {
				n += r.Weight.Bytes
			}
			return n
		}
		if rc.Baseline.Bytes != 410 || total(rc.Primary) != 410 || total(rc.Evidence) != 410 || total(rc.Blockers) != 410 || total(rc.BlockerGroups) != 410 {
			t.Errorf("%s: bytes are lost: baseline %d, classes %d, evidence %d, blockers %d, groups %d", c.program, rc.Baseline.Bytes,
				total(rc.Primary), total(rc.Evidence), total(rc.Blockers), total(rc.BlockerGroups))
		}
		if classBytes(rc.Blockers, c.blocker) != 400 || rc.CandidateRetirement.Bytes+rc.CandidateRetirementConditional.Bytes+rc.CandidateRetirementIncomplete.Bytes != 0 {
			t.Errorf("%s: blockers %+v, retirement %+v %+v %+v", c.program, rc.Blockers, rc.CandidateRetirement, rc.CandidateRetirementConditional, rc.CandidateRetirementIncomplete)
		}
		for _, x := range rc.Strategies {
			if x.Weight.Bytes != 0 {
				t.Errorf("%s: strategy %s claims %d bytes", c.program, x.ID, x.Weight.Bytes)
			}
		}
	}
}

// No rewriter supports a record with a channel, so reclaim does not put it to
// the shared decision. The report must still ask: the callee stores the record
// in itself, and what is loaded from it outlives the iteration.
func TestReclamationAsksAboutUnsupportedTypes(t *testing.T) {
	t.Parallel()
	rc := buildReclamation(t, `package main

type rec struct {
	n    int
	next *rec
	ch   chan int
}

var kept []*rec

var tot int

func link(r *rec) { r.next = r }

func Kept(n int) {
	for i := 0; i < n; i++ {
		r := &rec{n: i}
		link(r)
		kept = append(kept, r.next)
	}
}

func Confined(n int) {
	for i := 0; i < n; i++ {
		r := &rec{n: i}
		tot += r.n
	}
}

func main() {
	Kept(3)
	Confined(3)
	println(len(kept), tot)
}
`, coverage.Options{})
	k := reclamationSite(t, rc, "Kept")[0]
	if k.Primary != coverage.ReclaimUnresolved || k.Evidence != coverage.EvidenceNone || k.RetirementBoundary != "" || len(k.Blockers) != 1 || k.Blockers[0].Source != "stored_in_followed_memory" {
		t.Errorf("a record that is kept: %+v", k)
	}
	c := reclamationSite(t, rc, "Confined")[0]
	if c.Primary != coverage.ReclaimUniqueOwner || c.Evidence != coverage.EvidenceStatic || c.RetirementBoundary != "iteration_end" {
		t.Errorf("a confined record: %+v", c)
	}
}

// With contracts in force the shared decision declines a buffer passed to a
// contracted function. A contract alone leaves a conditional lifetime, also
// when a function in between makes the call. Together with an instance that
// was not analysed it does not.
func TestReclamationContractsAndTheSharedDecision(t *testing.T) {
	t.Parallel()
	prog := loadSource(t, `package main

import "bytes"

var hits int

func same(a, b []byte) bool { return bytes.Equal(a, b) }

func Wrapped(n int, want []byte) {
	for i := 0; i < n; i++ {
		b := make([]byte, 8+i)
		b[0] = byte(i)
		if same(b, want) {
			hits++
		}
	}
}

type runner interface{ run(n int) }

type box[T any] struct{ v T }

func (x *box[T]) run(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, 8+i)
		b[0] = byte(i)
		if bytes.Equal(b, nil) {
			hits++
		}
	}
}

func main() {
	Wrapped(2, nil)
	(&box[int]{}).run(2)
	for _, r := range []runner{&box[string]{}} {
		r.run(2)
	}
	println(hits)
}
`)
	prog.Contracts = contract.Builtin()
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
	if err != nil {
		t.Fatal(err)
	}
	s := reclamationSite(t, rep.Reclamation, "Wrapped")[0]
	if s.Primary != coverage.ReclaimConditional || s.Evidence != coverage.EvidenceConditional || !strings.Contains(strings.Join(s.Assumptions, "\n"), "bytes.Equal") ||
		!slices.Contains(s.Obligations, coverage.ObligationNoRetention) || len(s.Blockers) != 0 {
		t.Errorf("a contract behind a call: %+v", s)
	}
	n := 0
	for _, s := range rep.Reclamation.Sites {
		if !strings.Contains(s.Function, "box[") || !strings.HasSuffix(s.Function, ".run") {
			continue
		}
		n++
		if s.Primary != coverage.ReclaimUnresolved || s.PrimaryBlocker != "unknown_interface_target" || s.Blockers[len(s.Blockers)-1].Code != "unverified_contract" {
			t.Errorf("a contract and an instance that was not analysed: %+v", s)
		}
	}
	if n == 0 {
		t.Error("no site in run")
	}
}

// A release plan that is right but for a path with two releases, or none, has
// a cause of its own (#171). It is no missing implementation.
func TestReclamationReleaseNotUnique(t *testing.T) {
	t.Parallel()
	prog, _ := loadFixture(t, "ownership171/release_declined")
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range []string{"threeWay", "loopBreak", "recovered"} {
		s := reclamationSite(t, rep.Reclamation, fn)[0]
		want := coverage.Blocker{Code: "no_release_point_found", Group: coverage.GroupPrecision, Source: "release_not_unique_on_path"}
		if s.Primary != coverage.ReclaimUnresolved || s.RetirementBoundary != "" || s.CandidateReleases != 0 || len(s.Blockers) != 1 || s.Blockers[0] != want {
			t.Errorf("%s: %+v", fn, s)
		}
	}
}

// The report never asks whether a slot may be reused. The object stored in a
// slot reads the same when golife slots would reuse it (slot_control) and when
// it declines, and so also when slot reuse is switched off: other code can
// read the slot, which says nothing about a failed or missing analysis.
func TestReclamationDoesNotDependOnSlotReuse(t *testing.T) {
	t.Parallel()
	for program, eligible := range map[string]int{"slot_control": 1, "slot_iface_method": 0} {
		prog, err := load.Load(load.Options{Dir: filepath.Join(repoRoot(t), "testdata", "ownership171", program), Patterns: []string{"./..."}})
		if err != nil {
			t.Fatal(err)
		}
		if got := slotgen.Analyse(prog, "test").Summary.Eligible; got != eligible {
			t.Fatalf("%s: %d eligible stores, want %d", program, got, eligible)
		}
		rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
		if err != nil {
			t.Fatal(err)
		}
		stored := 0
		for _, s := range rep.Reclamation.Sites {
			if len(s.Blockers) == 1 && s.Blockers[0].Source == "store_escape" && s.PrimaryBlocker == "shared_mutable_state" && s.Primary == coverage.ReclaimRuntimeBookkeeping {
				stored++
			}
			if slices.Contains(s.Obligations, coverage.ObligationSharedOwnership) {
				t.Errorf("%s: a slot decision reached the report: %+v", program, s)
			}
		}
		if stored != 1 {
			t.Errorf("%s: %d stored objects, want 1", program, stored)
		}
	}
}

// An object in a field of a local variable is not known to be shared: the trace
// does not follow the variable. One in the argument array of append is passed
// on to the slice.
func TestReclamationStoreIntoALocalIsNoSharing(t *testing.T) {
	t.Parallel()
	rc := buildReclamation(t, `package main

type holder struct{ p []byte }

var (
	tot  int
	keep [][]byte
)

//go:noinline
func show(x *holder) { tot += len(x.p) }

func Field(n int) {
	b := make([]byte, n)
	var x holder
	x.p = b
	show(&x)
}

func Appended(n int) {
	b := make([]byte, n)
	keep = append(keep, b)
}

func main() {
	Field(8)
	Appended(8)
	println(tot, len(keep))
}
`, coverage.Options{})
	for fn, want := range map[string]coverage.Blocker{
		"Field":    {Code: "unresolved_pointer_alias", Group: coverage.GroupPrecision, Source: "store_escape_into_local"},
		"Appended": {Code: "shared_mutable_state", Group: coverage.GroupSemantic, Source: "store_escape"},
	} {
		if s := reclamationSite(t, rc, fn)[0]; len(s.Blockers) == 0 || s.Blockers[0] != want || s.PrimaryBlocker != want.Code {
			t.Errorf("%s: blockers %+v, want %+v first", fn, s.Blockers, want)
		}
	}
}

package coverage_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/load"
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
	if sum != rc.Baseline.Sites || rc.Baseline.Sites != rep.HeapSites {
		t.Fatalf("primary classes add to %d, baseline %d, heap sites %d", sum, rc.Baseline.Sites, rep.HeapSites)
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

// Issue #128 section 3: what each ownership shape is classified as. The
// expectation is the shape's lifetime under Go semantics, or unresolved where
// the analysis is known not to follow it.
func TestReclamationOwnershipShapes(t *testing.T) {
	prog, _ := loadFixture(t, "reclamation128_classes")
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{Reclamation: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ fn, primary, boundary string }{
		{"Borrow", coverage.ReclaimBoundedBorrow, "release_point"}, // joined goroutine
		{"mk", coverage.ReclaimTransferred, "release_point"},       // returned ownership
		{"Transfer", coverage.ReclaimTransferred, "release_point"}, // handed to a goroutine
		{"parse", coverage.ReclaimUnresolved, ""},                  // aggregate: append may replace its storage
	} {
		s := reclamationSite(t, rep.Reclamation, c.fn)[0]
		if s.Primary != c.primary || s.RetirementBoundary != c.boundary {
			t.Errorf("%s: got %s/%q, want %s/%q", c.fn, s.Primary, s.RetirementBoundary, c.primary, c.boundary)
		}
		if c.boundary != "" && len(s.Obligations) == 0 {
			t.Errorf("%s: a candidate boundary still lists its outstanding obligations", c.fn)
		}
	}
	for _, s := range rep.Reclamation.Sites {
		if strings.HasSuffix(s.Function, ".Header") {
			t.Errorf("a borrowed slice header is not an allocation: %+v", s)
		}
	}
}

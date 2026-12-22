package coverage_test

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
)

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
	for _, s := range reclamationSite(t, rc, "Persist") {
		if s.Primary != coverage.ReclaimUnresolved {
			t.Errorf("persistent storage must stay unresolved: %+v", s)
		}
	}
	for _, s := range reclamationSite(t, rc, "Cycle") {
		if s.Primary == coverage.ReclaimRuntimeBookkeeping || (s.PointerFree != nil && *s.PointerFree) {
			t.Errorf("a cyclic pointer-containing node is never a reference-counting opportunity: %+v", s)
		}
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

// With a profile, unmatched cost stays in the denominator as its own row.
func TestReclamationKeepsUnmatchedCostInTheBaseline(t *testing.T) {
	prog, analysis := loadFixture(t, "reclamation128")
	var spec []sampleSpec
	for _, s := range analysis.Sites {
		if strings.HasSuffix(s.Function, ".Confined") {
			spec = append(spec, sampleForSite(t, s, 4, 400))
		}
	}
	spec = append(spec, sampleSpec{function: "example.com/elsewhere.Missing", file: "missing.go", line: 9, objects: 1, bytes: 100})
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
}

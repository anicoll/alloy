package coverage_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(filepath.Dir(wd))
}

func loadFixture(t *testing.T, name string) (*load.Program, *lifetime.Report) {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "testdata", name)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return prog, lifetime.Analyse(prog, "test")
}

func siteByDecision(t *testing.T, rep *lifetime.Report, decision string) lifetime.SiteReport {
	t.Helper()
	for _, s := range rep.Sites {
		if s.Decision == decision && s.Kind == "make_slice" {
			return s
		}
	}
	t.Fatalf("no %s make_slice site in %+v", decision, rep.Sites)
	return lifetime.SiteReport{}
}

func parsePosition(t *testing.T, position string) (string, int) {
	t.Helper()
	parts := strings.Split(position, ":")
	if len(parts) < 3 {
		t.Fatalf("position %q has no file:line:column", position)
	}
	line, err := strconv.Atoi(parts[len(parts)-2])
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(parts[:len(parts)-2]...), line
}

type sampleSpec struct {
	function string
	file     string
	line     int
	objects  int64
	bytes    int64
}

func writeProfile(t *testing.T, specs []sampleSpec) string {
	t.Helper()
	prof := &profile.Profile{
		SampleType: []*profile.ValueType{
			{Type: "alloc_objects", Unit: "count"},
			{Type: "alloc_space", Unit: "bytes"},
		},
	}
	var fnID, locID uint64
	for _, spec := range specs {
		fnID++
		fn := &profile.Function{ID: fnID, Name: spec.function, Filename: spec.file}
		locID++
		loc := &profile.Location{ID: locID, Line: []profile.Line{{Function: fn, Line: int64(spec.line)}}}
		prof.Function = append(prof.Function, fn)
		prof.Location = append(prof.Location, loc)
		prof.Sample = append(prof.Sample, &profile.Sample{
			Location: []*profile.Location{loc},
			Value:    []int64{spec.objects, spec.bytes},
		})
	}
	path := filepath.Join(t.TempDir(), "mem.prof")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := prof.Write(f); err != nil {
		t.Fatal(err)
	}
	return path
}

func sampleForSite(t *testing.T, site lifetime.SiteReport, objects, bytes int64) sampleSpec {
	t.Helper()
	file, line := parsePosition(t, site.Position)
	return sampleSpec{function: site.Function, file: file, line: line, objects: objects, bytes: bytes}
}

// TestCoverageAttributesProfileToCandidateSite validates the
// deterministic synthetic attribution path: a profile sample for a
// candidate heap site is counted in candidate objects/bytes, an
// unmatched sample is preserved in the denominator, and candidates
// remain separate from checked results.
func TestCoverageAttributesProfileToCandidateSite(t *testing.T) {
	prog, analysis := loadFixture(t, "target_transfer")
	site := siteByDecision(t, analysis, lifetime.DecisionCandidate)
	profilePath := writeProfile(t, []sampleSpec{
		sampleForSite(t, site, 3, 30),
		{function: "example.com/elsewhere.Missing", file: "missing.go", line: 9999, objects: 2, bytes: 20},
	})

	rep, err := coverage.Build(prog, "test", profilePath)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Build.GoVersion == "" || rep.Build.GOARCH == "" {
		t.Fatalf("coverage must record build info, got %+v", rep.Build)
	}
	if rep.Profile == nil || rep.Profile.AllocObjects != 5 || rep.Profile.AllocBytes != 50 {
		t.Fatalf("profile totals=%+v, want 5 objects/50 bytes in denominator", rep.Profile)
	}
	if rep.ObjectsByCategory[coverage.CategoryCandidate] != 3 || rep.BytesByCategory[coverage.CategoryCandidate] != 30 {
		t.Fatalf("candidate attribution objects=%d bytes=%d, want 3/30 (all: %v %v)",
			rep.ObjectsByCategory[coverage.CategoryCandidate], rep.BytesByCategory[coverage.CategoryCandidate],
			rep.ObjectsByCategory, rep.BytesByCategory)
	}
	if rep.SitesByCategory[coverage.CategoryChecked] != 0 || rep.BytesByCategory[coverage.CategoryChecked] != 0 {
		t.Fatalf("candidates with pending checks must not count as checked: %+v", rep.SitesByCategory)
	}
	if rep.UnmatchedObjects != 2 || rep.UnmatchedBytes != 20 {
		t.Fatalf("unmatched=%d/%d, want 2/20", rep.UnmatchedObjects, rep.UnmatchedBytes)
	}
	if rep.DynamicObjectCoverage == nil || *rep.DynamicObjectCoverage != 0.6 {
		t.Fatalf("dynamic coverage=%v, want 0.6", rep.DynamicObjectCoverage)
	}
	if rep.AllocatedByteCoverage == nil || *rep.AllocatedByteCoverage != 0.6 {
		t.Fatalf("byte coverage=%v, want 0.6", rep.AllocatedByteCoverage)
	}
	if rep.CheckedByteCoverage == nil || *rep.CheckedByteCoverage != 0 {
		t.Fatalf("checked byte coverage=%v, want 0", rep.CheckedByteCoverage)
	}
	found := false
	for _, attr := range rep.SiteAttributions {
		if attr.ID == site.ID && attr.Objects == 3 && attr.Bytes == 30 {
			found = true
		}
	}
	if !found {
		t.Fatalf("site attribution for %s not found in %+v", site.ID, rep.SiteAttributions)
	}
}

// TestCoverageRanksUnsupportedPatternsByBytes validates that an
// unknown heap site's attributed bytes drive the unsupported-pattern
// ranking and byte share.
func TestCoverageRanksUnsupportedPatternsByBytes(t *testing.T) {
	prog, analysis := loadFixture(t, "global_store")
	site := siteByDecision(t, analysis, lifetime.DecisionUnknown)
	profilePath := writeProfile(t, []sampleSpec{
		sampleForSite(t, site, 5, 50),
		{function: "example.com/elsewhere.Missing", file: "missing.go", line: 9999, objects: 1, bytes: 10},
	})

	rep, err := coverage.Build(prog, "test", profilePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.UnsupportedPatterns) == 0 {
		t.Fatal("expected unsupported patterns")
	}
	top := rep.UnsupportedPatterns[0]
	if top.Reason != "store_escape" || top.Bytes != 50 || top.Objects != 5 {
		t.Fatalf("top unsupported pattern=%+v, want store_escape 5/50", top)
	}
	if top.ByteShare == nil || *top.ByteShare != float64(50)/60 {
		t.Fatalf("top byte share=%v, want 50/60", top.ByteShare)
	}
}

// TestCoveragePreservesAmbiguousAttribution validates that a profile
// sample matching multiple heap sites on one line is reported as
// ambiguous instead of being attributed to either site.
func TestCoveragePreservesAmbiguousAttribution(t *testing.T) {
	prog, analysis := loadFixture(t, "coverage_ambiguous")
	site := siteByDecision(t, analysis, lifetime.DecisionUnknown)
	profilePath := writeProfile(t, []sampleSpec{sampleForSite(t, site, 2, 20)})

	rep, err := coverage.Build(prog, "test", profilePath)
	if err != nil {
		t.Fatal(err)
	}
	if rep.AmbiguousObjects != 2 || rep.AmbiguousBytes != 20 {
		t.Fatalf("ambiguous=%d/%d, want 2/20", rep.AmbiguousObjects, rep.AmbiguousBytes)
	}
	if rep.ObjectsByCategory[coverage.CategoryUnknown] != 0 {
		t.Fatalf("ambiguous sample must not be attributed to unknown sites, got %d", rep.ObjectsByCategory[coverage.CategoryUnknown])
	}
}

// TestCoverageWithoutProfileIsStaticOnly validates that omitting a
// profile still yields machine-readable static site coverage with no
// fabricated dynamic rates.
func TestCoverageWithoutProfileIsStaticOnly(t *testing.T) {
	prog, _ := loadFixture(t, "target_transfer")
	rep, err := coverage.Build(prog, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Profile != nil || rep.DynamicObjectCoverage != nil || rep.AllocatedByteCoverage != nil {
		t.Fatalf("no-profile report must not fabricate dynamic coverage: %+v", rep.Profile)
	}
	if rep.HeapSites == 0 || rep.CandidateSiteCoverage == nil {
		t.Fatalf("expected heap sites and static coverage, got heap=%d coverage=%v", rep.HeapSites, rep.CandidateSiteCoverage)
	}
}

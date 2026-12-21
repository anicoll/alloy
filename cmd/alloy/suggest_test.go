package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/pprof/profile"

	suggestpkg "github.com/anicoll/alloy/internal/suggest"
)

const sameLineMain = `package main

import "fmt"

func consume(b []byte) int {
	s := 0
	for _, c := range b {
		s += int(c)
	}
	return s
}

func processTwo(msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		a, b := make([]byte, len(m)), make([]byte, len(m))
		copy(a, m)
		copy(b, m)
		total += consume(a) + consume(b)
	}
	return total
}

func main() {
	fmt.Println(processTwo([][]byte{[]byte("hello"), []byte("world!")}))
}
`

type profSample struct {
	function string
	file     string
	line     int64
	objects  int64
	bytes    int64
}

func writeSyntheticProfile(t *testing.T, samples ...profSample) string {
	t.Helper()
	prof := &profile.Profile{
		SampleType: []*profile.ValueType{
			{Type: "alloc_objects", Unit: "count"},
			{Type: "alloc_space", Unit: "bytes"},
		},
		PeriodType: &profile.ValueType{Type: "alloc_space", Unit: "bytes"},
		Period:     512,
	}
	var id uint64
	for _, ss := range samples {
		id++
		fn := &profile.Function{ID: id, Name: ss.function, Filename: ss.file}
		id++
		loc := &profile.Location{ID: id, Line: []profile.Line{{Function: fn, Line: ss.line}}}
		prof.Function = append(prof.Function, fn)
		prof.Location = append(prof.Location, loc)
		prof.Sample = append(prof.Sample, &profile.Sample{
			Location: []*profile.Location{loc},
			Value:    []int64{ss.objects, ss.bytes},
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

func suggestJSON(t *testing.T, dir string, args ...string) suggestpkg.Report {
	t.Helper()
	stdout, stderr, code := runAlloy(t, dir, nil, append([]string{"suggest", "-format=json"}, args...)...)
	if code != 0 {
		t.Fatalf("suggest %v exit=%d stderr=%s stdout=%s", args, code, stderr, stdout)
	}
	var rep suggestpkg.Report
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("decode suggest JSON: %v\n%s", err, stdout)
	}
	if rep.SchemaVersion != suggestpkg.SchemaVersion {
		t.Fatalf("schema_version = %d, want %d", rep.SchemaVersion, suggestpkg.SchemaVersion)
	}
	return rep
}

// positionParts splits "file:line:col" (file may contain colons only as
// a Windows drive; fixtures are unix paths).
func positionParts(t *testing.T, position string) (string, int64) {
	t.Helper()
	parts := strings.Split(position, ":")
	if len(parts) < 3 {
		t.Fatalf("position %q is not file:line:col", position)
	}
	line, err := strconv.ParseInt(parts[len(parts)-2], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(parts[:len(parts)-2], ":"), line
}

func findSuggestion(t *testing.T, rep *suggestpkg.Report, fnSubstr string) suggestpkg.Suggestion {
	t.Helper()
	for _, s := range rep.Suggestions {
		if strings.Contains(s.Function, fnSubstr) {
			return s
		}
	}
	t.Fatalf("no suggestion for %q in %+v", fnSubstr, rep.Suggestions)
	return suggestpkg.Suggestion{}
}

func sampleFor(t *testing.T, s suggestpkg.Suggestion, profileFunc string, objects, bytes int64) profSample {
	t.Helper()
	file, line := positionParts(t, s.Position)
	return profSample{function: profileFunc, file: file, line: line, objects: objects, bytes: bytes}
}

func warningCodes(rep *suggestpkg.Report) map[string]bool {
	out := map[string]bool{}
	for _, w := range rep.Warnings {
		out[w.Code] = true
	}
	return out
}

func eligibilityOf(rep *suggestpkg.Report, siteID string) string {
	for _, s := range rep.Suggestions {
		if s.SiteID == siteID {
			return s.Eligibility
		}
	}
	return ""
}

// Issue #132 AC1/AC3: static-only suggest ranks the eligible site first
// with its preview; a profile then ranks by observed bytes.
func TestSuggestStaticAndProfiled(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	before := snapshotTree(t, dir)

	rep := suggestJSON(t, dir, ".")
	if rep.Profile != nil || rep.RankBy != "static" {
		t.Fatalf("static suggest: profile=%+v rank_by=%q", rep.Profile, rep.RankBy)
	}
	if len(rep.Suggestions) == 0 {
		t.Fatal("no suggestions")
	}
	top := rep.Suggestions[0]
	if top.Eligibility != suggestpkg.Eligible || !top.Preview.Applies {
		t.Fatalf("static top suggestion must be the eligible previewed site: %+v", top)
	}
	if !strings.Contains(top.Preview.Diff, "alloyReuseStorage") {
		t.Errorf("preview diff missing rewrite:\n%s", top.Preview.Diff)
	}
	if top.Attribution != suggestpkg.AttrStatic {
		t.Errorf("static attribution = %q", top.Attribution)
	}
	process := findSuggestion(t, &rep, "process")
	profilePath := writeSyntheticProfile(t, sampleFor(t, process, "main.process", 1000, 100000))

	rep = suggestJSON(t, dir, "-profile="+profilePath, ".")
	if rep.RankBy != "bytes" || rep.Profile == nil {
		t.Fatalf("profiled suggest: rank_by=%q profile=%+v", rep.RankBy, rep.Profile)
	}
	if rep.Profile.Period != 512 || rep.Profile.PeriodType != "alloc_space" {
		t.Errorf("profile provenance missing sampling info: %+v", rep.Profile)
	}
	got := findSuggestion(t, &rep, "process")
	if got.Cost.Bytes != 100000 || got.Attribution != suggestpkg.AttrExact {
		t.Errorf("process cost = %+v attribution=%q", got.Cost, got.Attribution)
	}
	if rep.Totals.Eligible.Bytes != 100000 || rep.Totals.MeasuredSavings.Bytes != 0 {
		t.Errorf("eligible=%d measured=%d, want 100000/0 (savings are not measured from a baseline profile)", rep.Totals.Eligible.Bytes, rep.Totals.MeasuredSavings.Bytes)
	}
	if !strings.Contains(rep.Suggestions[0].SiteID, "process") {
		t.Errorf("bytes ranking must put the heavy site first, got %v", rep.Suggestions[0].SiteID)
	}
	// Synthetic profiles carry no mapping binary: provenance is honestly
	// unverifiable, never silently trusted.
	if rep.ProfileConfidence != suggestpkg.ConfidenceUnverifiable {
		t.Errorf("confidence = %q, want unverifiable for a synthetic profile", rep.ProfileConfidence)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, dir))
}

// Issue #132 AC3/AC5: a high-cost retained alias ranks first by cost but
// stays declined with its retention root; changing weights does not
// change the safety decision.
func TestSuggestRetainedAliasHighCost(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, aliasMain, nil)
	static := suggestJSON(t, dir, ".")
	alias := findSuggestion(t, &static, "process")
	heavy := writeSyntheticProfile(t, sampleFor(t, alias, "main.process", 99999, 9000000))
	rep := suggestJSON(t, dir, "-profile="+heavy, ".")
	top := rep.Suggestions[0]
	if top.SiteID != alias.SiteID {
		t.Fatalf("heavy retained alias must rank first by cost, got %v", top.SiteID)
	}
	if top.Eligibility != suggestpkg.Declined {
		t.Errorf("retained alias eligibility = %q, want declined (profiles never grant eligibility)", top.Eligibility)
	}
	if !strings.Contains(top.RetentionRoot, "sink") {
		t.Errorf("retention root = %q, want the package-level sink", top.RetentionRoot)
	}
	if rep.Totals.Eligible.Bytes != 0 {
		t.Errorf("eligible bytes = %d, want 0: the heavy site is declined", rep.Totals.Eligible.Bytes)
	}

	light := writeSyntheticProfile(t, sampleFor(t, alias, "main.process", 1, 10))
	repLight := suggestJSON(t, dir, "-profile="+light, ".")
	if eligibilityOf(&repLight, alias.SiteID) != eligibilityOf(&rep, alias.SiteID) {
		t.Errorf("eligibility changed with profile weights: %q vs %q", eligibilityOf(&repLight, alias.SiteID), eligibilityOf(&rep, alias.SiteID))
	}
}

// Issue #132 AC5: same-line sites are ambiguous in the profile and in
// explain selection.
func TestSuggestSameLineAmbiguous(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, sameLineMain, nil)
	rep := suggestJSON(t, dir, ".")
	var sites []suggestpkg.Suggestion
	for _, s := range rep.Suggestions {
		if strings.Contains(s.Function, "processTwo") {
			sites = append(sites, s)
		}
	}
	if len(sites) != 2 {
		t.Fatalf("want the two same-line sites, got %+v", sites)
	}
	if sites[0].Position == sites[1].Position {
		t.Fatalf("same-line fixtures must have distinct columns: %v", sites)
	}
	prof := writeSyntheticProfile(t, sampleFor(t, sites[0], "main.processTwo", 42, 42000))
	rep = suggestJSON(t, dir, "-profile="+prof, ".")
	if rep.Totals.Ambiguous.Bytes != 42000 {
		t.Fatalf("ambiguous bytes = %d, want 42000; totals=%+v", rep.Totals.Ambiguous.Bytes, rep.Totals)
	}
	for _, s := range rep.Suggestions {
		if strings.Contains(s.Function, "processTwo") && s.Cost.Bytes != 0 {
			t.Errorf("ambiguous cost must land on no site: %+v", s)
		}
	}
	if !warningCodes(&rep)[suggestpkg.WarnAmbiguousSites] {
		t.Errorf("expected ambiguous_sites warning: %v", rep.Warnings)
	}

	// Explain by exact ID works; by shared position is refused.
	stdout, stderr, code := runAlloy(t, dir, nil, "explain", "-site="+sites[0].SiteID, ".")
	if code != 0 || !strings.Contains(stdout, "processTwo") {
		t.Fatalf("explain by ID exit=%d stderr=%s stdout=%.300s", code, stderr, stdout)
	}
	file, line := positionParts(t, sites[0].Position)
	_, stderr, code = runAlloy(t, dir, nil, "explain", "-site="+file+":"+strconv.FormatInt(line, 10), ".")
	if code == 0 || !strings.Contains(stderr, "ambiguous") {
		t.Errorf("explain by shared file:line must fail ambiguous: exit=%d stderr=%s", code, stderr)
	}
	_, stderr, code = runAlloy(t, dir, nil, "explain", "-site=/nonexistent.go:1:1", ".")
	if code == 0 {
		t.Errorf("explain of an unknown site must fail, stderr=%s", stderr)
	}
}

// Issue #132 AC2/AC5: a stale profile (source newer than the profile) is
// flagged and confidence drops.
func TestSuggestStaleProfileFlagged(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	rep := suggestJSON(t, dir, ".")
	process := findSuggestion(t, &rep, "process")
	profPath := writeSyntheticProfile(t, sampleFor(t, process, "main.process", 10, 1000))
	st, err := os.Stat(profPath)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "main.go")
	later := st.ModTime().Add(time.Hour)
	if err := os.Chtimes(src, later, later); err != nil {
		t.Fatal(err)
	}
	rep = suggestJSON(t, dir, "-profile="+profPath, ".")
	if !warningCodes(&rep)[suggestpkg.WarnStaleProfile] {
		t.Fatalf("stale profile must warn: %v", rep.Warnings)
	}
	if rep.ProfileConfidence != suggestpkg.ConfidenceLow {
		t.Errorf("stale profile confidence = %q, want low", rep.ProfileConfidence)
	}
}

// Issue #132 AC4/AC5: dependency cost and missing samples stay visible.
func TestSuggestDependencyAndEmptyProfile(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	depProf := writeSyntheticProfile(t, profSample{
		function: "example.com/dep.Do", file: "/mod/dep.go", line: 3, objects: 5, bytes: 5000,
	})
	rep := suggestJSON(t, dir, "-profile="+depProf, ".")
	if rep.Totals.Profile.Bytes != 5000 || rep.Totals.Unmatched.Bytes != 5000 || rep.Totals.Attributed.Bytes != 0 {
		t.Fatalf("totals = %+v, want all cost unmatched-but-visible", rep.Totals)
	}
	var found bool
	for _, g := range rep.Unmatched {
		if g.Kind == "dependency" && g.Cost.Bytes == 5000 {
			found = true
		}
	}
	if !found {
		t.Errorf("dependency group missing: %+v", rep.Unmatched)
	}
	for _, s := range rep.Suggestions {
		if strings.Contains(s.Function, "dep") {
			t.Errorf("dependency cost must not become an analysed suggestion: %+v", s)
		}
	}

	emptyProf := writeSyntheticProfile(t)
	rep = suggestJSON(t, dir, "-profile="+emptyProf, ".")
	if !warningCodes(&rep)[suggestpkg.WarnEmptyProfile] {
		t.Errorf("empty profile must warn: %v", rep.Warnings)
	}
}

// Issue #132 AC1: explain selector discipline and flag validation.
func TestExplainValidation(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, eligibleMain, nil)
	if _, stderr, code := runAlloy(t, dir, nil, "explain", "."); code == 0 || !strings.Contains(stderr, "-site") {
		t.Errorf("explain without selector: exit=%d stderr=%s", code, stderr)
	}
	if _, stderr, code := runAlloy(t, dir, nil, "suggest", "-optimise", "."); code == 0 {
		t.Errorf("suggest -optimise must be rejected, stderr=%s", stderr)
	}
	if _, stderr, code := runAlloy(t, dir, nil, "suggest", "-rank=bytes", "."); code == 0 || !strings.Contains(stderr, "-profile") {
		t.Errorf("-rank without -profile: exit=%d stderr=%s", code, stderr)
	}
	if _, stderr, code := runAlloy(t, dir, nil, "analyse", "-profile=x.prof", "."); code == 0 {
		t.Errorf("analyse -profile must be rejected, stderr=%s", stderr)
	}
	// Positional selector form: patterns then site.
	rep := suggestJSON(t, dir, ".")
	process := findSuggestion(t, &rep, "process")
	stdout, stderr, code := runAlloy(t, dir, nil, "explain", ".", process.SiteID)
	if code != 0 || !strings.Contains(stdout, "alloyReuseStorage") {
		t.Errorf("explain positional selector: exit=%d stderr=%s stdout=%.300s", code, stderr, stdout)
	}
}

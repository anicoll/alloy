package appendgen_test

import (
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/internal/appendgen"
)

// growthSample is one allocation of n bytes made by runtime.growslice
// called from file:line.
func growthSample(prof *profile.Profile, file string, line int64, n int64) {
	fnGrow := &profile.Function{ID: uint64(len(prof.Function) + 1), Name: "runtime.growslice", Filename: "runtime/slice.go"}
	fnUser := &profile.Function{ID: uint64(len(prof.Function) + 2), Name: "app.build", Filename: file}
	prof.Function = append(prof.Function, fnGrow, fnUser)
	l1 := &profile.Location{ID: uint64(len(prof.Location) + 1), Line: []profile.Line{{Function: fnGrow, Line: 100}}}
	l2 := &profile.Location{ID: uint64(len(prof.Location) + 2), Line: []profile.Line{{Function: fnUser, Line: line}}}
	prof.Location = append(prof.Location, l1, l2)
	prof.Sample = append(prof.Sample, &profile.Sample{Location: []*profile.Location{l1, l2}, Value: []int64{1, n}})
}

func otherSample(prof *profile.Profile, n int64) {
	fn := &profile.Function{ID: uint64(len(prof.Function) + 1), Name: "runtime.makeslice", Filename: "runtime/slice.go"}
	prof.Function = append(prof.Function, fn)
	l := &profile.Location{ID: uint64(len(prof.Location) + 1), Line: []profile.Line{{Function: fn, Line: 1}}}
	prof.Location = append(prof.Location, l)
	prof.Sample = append(prof.Sample, &profile.Sample{Location: []*profile.Location{l}, Value: []int64{1, n}})
}

func siteLine(t *testing.T, by map[string][]appendgen.Site, fn string) (string, int64) {
	t.Helper()
	s := site(t, by, fn)
	file, line, ok := splitPos(s.Position)
	if !ok {
		t.Fatalf("bad position %q", s.Position)
	}
	return file, line
}

func splitPos(p string) (string, int64, bool) {
	i := strings.LastIndex(p, ":")
	j := strings.LastIndex(p[:i], ":")
	var n int64
	for _, c := range p[j+1 : i] {
		n = n*10 + int64(c-'0')
	}
	return p[:j], n, true
}

// Bytes allocated by growslice are credited to the append statement that
// called it, and the weighted report says how much of that growth the
// analysis understood, how much it could retire or reuse, and how much it
// could not attribute at all.
func TestWeightedCoverageAttributesGrowthBytesToAppendSites(t *testing.T) {
	rep, by := analyse(t)
	prof := &profile.Profile{SampleType: []*profile.ValueType{{Type: "alloc_objects", Unit: "count"}, {Type: "alloc_space", Unit: "bytes"}}}
	f1, l1 := siteLine(t, by, "loopAccumulate") // previous dead, result local: reusable
	f2, l2 := siteLine(t, by, "resultReturned") // previous dead, result escapes
	f3, l3 := siteLine(t, by, "retainedAlias")  // previous retained
	growthSample(prof, f1, l1, 1000)
	growthSample(prof, f1, l1, 24) // a second growth at the same site accumulates
	growthSample(prof, f2, l2, 500)
	growthSample(prof, f3, l3, 250)
	growthSample(prof, f1, 1, 300) // growth in a helper the analysis has no site for
	otherSample(prof, 4000)        // not growth

	w := appendgen.Weigh(rep, prof)
	want := map[string]int64{
		"total": 6074, "growth": 2074, "matched": 1774, "unmatched": 300,
		"dead": 1524, "retained": 250, "escapes": 500, "eligibleReuse": 1024,
	}
	got := map[string]int64{
		"total": w.TotalBytes, "growth": w.GrowthBytes, "matched": w.MatchedBytes, "unmatched": w.UnmatchedBytes,
		"dead": w.PreviousDeadBytes, "retained": w.PreviousRetainedByte, "escapes": w.ResultEscapesBytes,
		"eligibleReuse": w.EligibleBytes[appendgen.GrowthReuse],
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %d, want %d (%+v)", k, got[k], v, got)
		}
	}
	if w.SampleType != "alloc_space" {
		t.Errorf("must weigh bytes, not objects: %s", w.SampleType)
	}
	if len(w.TopUnmatched) != 1 || w.TopUnmatched[0].Bytes != 300 {
		t.Errorf("the unattributed growth must be named: %+v", w.TopUnmatched)
	}
	if len(w.Sites) != 3 || w.Sites[0].Bytes != 1024 {
		t.Errorf("sites must be ranked by bytes: %+v", w.Sites)
	}
}

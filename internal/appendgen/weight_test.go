package appendgen_test

import (
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/internal/appendgen"
)

// growthSample is an allocation of n bytes whose leaf frame is file:line,
// the shape the Go runtime records (it trims runtime.growslice).
func growthSample(prof *profile.Profile, file string, line int64, n int64) {
	fnUser := &profile.Function{ID: uint64(len(prof.Function) + 1), Name: "app.build", Filename: file}
	prof.Function = append(prof.Function, fnUser)
	l := &profile.Location{ID: uint64(len(prof.Location) + 1), Line: []profile.Line{{Function: fnUser, Line: line}}}
	prof.Location = append(prof.Location, l)
	prof.Sample = append(prof.Sample, &profile.Sample{Location: []*profile.Location{l}, Value: []int64{1, n}})
}

// helperSample is growth by a named helper (slices.Grow) or by an explicit
// growslice frame, neither of which has an analysed site.
func helperSample(prof *profile.Profile, name string, n int64, viaGrowslice bool) {
	fn := &profile.Function{ID: uint64(len(prof.Function) + 1), Name: name, Filename: "lib/" + name + ".go"}
	prof.Function = append(prof.Function, fn)
	l := &profile.Location{ID: uint64(len(prof.Location) + 1), Line: []profile.Line{{Function: fn, Line: 7}}}
	prof.Location = append(prof.Location, l)
	locs := []*profile.Location{l}
	if viaGrowslice {
		g := &profile.Function{ID: uint64(len(prof.Function) + 1), Name: "reflect.growslice", Filename: "reflect/value.go"}
		prof.Function = append(prof.Function, g)
		gl := &profile.Location{ID: uint64(len(prof.Location) + 1), Line: []profile.Line{{Function: g, Line: 1}}}
		prof.Location = append(prof.Location, gl)
		locs = []*profile.Location{gl, l}
	}
	prof.Sample = append(prof.Sample, &profile.Sample{Location: locs, Value: []int64{1, n}})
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
	helperSample(prof, "slices.Grow", 200, false) // growth in a helper the analysis has no site for
	helperSample(prof, "app.decode", 100, true)   // explicit growslice frame, no analysed site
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
	if len(w.TopUnmatched) != 2 || w.TopUnmatched[0].Bytes != 200 || w.TopUnmatched[1].Bytes != 100 {
		t.Errorf("the unattributed growth must be named: %+v", w.TopUnmatched)
	}
	if len(w.Sites) != 3 || w.Sites[0].Bytes != 1024 {
		t.Errorf("sites must be ranked by bytes: %+v", w.Sites)
	}
}

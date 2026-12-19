package attribution

import (
	"math"
	"testing"

	"github.com/google/pprof/profile"
)

// withValues overrides the per-sample [alloc_objects, alloc_space] values
// that prof assigns.
func withValues(p *profile.Profile, vals ...[]int64) *profile.Profile {
	for i, v := range vals {
		p.Sample[i].Value = v
	}
	return p
}

func report(t *testing.T, p *profile.Profile, opts Options) *Report {
	t.Helper()
	rep, err := FromProfile(p, "t", opts)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func rows(rep *Report, dim string) map[string]Group {
	m := map[string]Group{}
	for _, g := range rep.Groups[dim] {
		m[g.Key] = g
	}
	return m
}

func keysInOrder(gs []Group) []string {
	var ks []string
	for _, g := range gs {
		ks = append(ks, g.Key)
	}
	return ks
}

func TestSampleTypesNeedBothAndMayComeInEitherOrder(t *testing.T) {
	p := prof([][]frameSpec{{{"bufio.A", "/a.go"}}})
	p.SampleType = []*profile.ValueType{{Type: "alloc_space"}, {Type: "alloc_objects"}}
	p.Sample[0].Value = []int64{300, 3}
	rep := report(t, p, Options{})
	if rep.Total.Bytes != 300 || rep.Total.Objects != 3 {
		t.Errorf("total = %+v, want 3 objects / 300 bytes with space listed first", rep.Total)
	}

	for _, only := range []string{"alloc_space", "alloc_objects"} {
		q := prof([][]frameSpec{{{"bufio.A", "/a.go"}}})
		q.SampleType = []*profile.ValueType{{Type: only}, {Type: "inuse_space"}}
		q.Sample[0].Value = []int64{1, 1}
		if _, err := FromProfile(q, "t", Options{}); err == nil {
			t.Errorf("profile with only %s accepted", only)
		}
	}
}

func TestSamplesTooShortForTheSampleTypesAreIgnored(t *testing.T) {
	for _, order := range [][]string{{"alloc_objects", "alloc_space"}, {"alloc_space", "alloc_objects"}} {
		p := prof([][]frameSpec{{{"bufio.A", "/a.go"}}}, [][]frameSpec{{{"bufio.B", "/a.go"}}})
		p.SampleType = []*profile.ValueType{{Type: order[0]}, {Type: order[1]}}
		withValues(p, []int64{7}, []int64{2, 200})
		rep := report(t, p, Options{})
		wantObjects, wantBytes := int64(2), int64(200)
		if order[0] == "alloc_space" {
			wantObjects, wantBytes = 200, 2
		}
		if rep.Total.Objects != wantObjects || rep.Total.Bytes != wantBytes {
			t.Errorf("order %v: total = %+v, want %d objects / %d bytes", order, rep.Total, wantObjects, wantBytes)
		}
	}
}

func TestRowsWithoutAKeyAreLabelledByTheirClass(t *testing.T) {
	// One sample with no frames at all, one whose function has no source file.
	p := prof([][]frameSpec{}, [][]frameSpec{{{"main.f", ""}}})
	for name, r := range map[string]*Resolver{"nil resolver": nil, "resolver": testResolver()} {
		rep := report(t, p, Options{Resolver: r})
		wantModule := "(application)"
		if r != nil {
			wantModule = "example.com/app"
		}
		want := map[string][]string{
			ByModule:   {"(unresolved)", wantModule},
			ByPackage:  {"(unresolved)", "main"},
			ByFunction: {"(unresolved)", "main.f"},
			ByLocation: {"(unresolved)", "(application)"},
		}
		for dim, keys := range want {
			got := rows(rep, dim)
			if len(got) != len(keys) {
				t.Errorf("%s: %s rows = %v, want keys %v", name, dim, keysInOrder(rep.Groups[dim]), keys)
			}
			for _, k := range keys {
				if _, ok := got[k]; !ok {
					t.Errorf("%s: %s has no row %q (rows %v)", name, dim, k, keysInOrder(rep.Groups[dim]))
				}
			}
		}
	}
}

func TestRowsAreHeaviestFirstTiesByKeyAndTopFoldsTheRest(t *testing.T) {
	build := func() *profile.Profile {
		return withValues(prof(
			[][]frameSpec{{{"bufio.C", "/a.go"}}},
			[][]frameSpec{{{"bufio.Z", "/a.go"}}},
			[][]frameSpec{{{"bufio.B", "/a.go"}}},
		), []int64{2, 100}, []int64{3, 300}, []int64{1, 100})
	}
	opts := Options{Resolver: testResolver(), GroupBy: []string{ByFunction}}

	got := keysInOrder(report(t, build(), opts).Groups[ByFunction])
	want := []string{"bufio.Z", "bufio.B", "bufio.C"} // heaviest first even though Z sorts last by name
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}

	opts.Top = 3
	rep := report(t, build(), opts)
	if len(rep.Groups[ByFunction]) != 3 || len(rep.Omitted) != 0 {
		t.Errorf("Top equal to the row count must fold nothing: rows %v omitted %v", keysInOrder(rep.Groups[ByFunction]), rep.Omitted)
	}

	opts.Top = 1
	rep = report(t, build(), opts)
	rs := rep.Groups[ByFunction]
	if len(rs) != 2 || rs[0].Key != "bufio.Z" || rs[1].Key != "other" {
		t.Fatalf("rows = %v", keysInOrder(rs))
	}
	if o := rs[1]; o.Objects != 3 || o.Bytes != 200 || math.Abs(o.Share-0.4) > 1e-9 {
		t.Errorf("other = %+v, want 3 objects, 200 bytes, share 0.4", o)
	}
	if math.Abs(rs[0].Share-0.6) > 1e-9 {
		t.Errorf("Z share = %v, want 0.6", rs[0].Share)
	}
}

func TestSharesAreZeroWhenTheProfileIsEmpty(t *testing.T) {
	rep := report(t, withValues(prof([][]frameSpec{{{"bufio.A", "/a.go"}}}), []int64{0, 0}), Options{})
	var all []Group
	all = append(all, rep.ByClass...)
	for _, rs := range rep.Groups {
		all = append(all, rs...)
	}
	for _, g := range all {
		if g.Share != 0 || math.IsNaN(g.Share) {
			t.Errorf("row %q share = %v, want 0", g.Key, g.Share)
		}
	}
}

func TestCostsAccumulateAcrossSamplesAndDetailIsOnlyOnFunctionAndLocationRows(t *testing.T) {
	inl := [][]frameSpec{{{"bufio.inl", "/b.go"}, {"net/http.serve", "/s.go"}}}
	plain := [][]frameSpec{{{"bufio.plain", "/b.go"}}, {{"net/http.read", "/s.go"}}}
	p := withValues(prof(inl, inl, plain, plain), []int64{2, 100}, []int64{2, 100}, []int64{3, 50}, []int64{3, 50})
	rep := report(t, p, Options{})

	if rep.Total.Objects != 10 || rep.Total.Bytes != 300 {
		t.Errorf("total = %+v, want 10 objects / 300 bytes", rep.Total)
	}
	fns := rows(rep, ByFunction)
	if g := fns["bufio.inl"]; g.Objects != 4 || g.Bytes != 200 || g.InlinedBytes != 200 || len(g.InlinedInto) != 1 || g.InlinedInto[0] != "net/http.serve" {
		t.Errorf("bufio.inl = %+v", g)
	}
	if g := fns["bufio.plain"]; g.Objects != 6 || g.Bytes != 100 || len(g.Callers) != 1 || g.Callers[0] != (CallerCost{"net/http.read", 100}) {
		t.Errorf("bufio.plain = %+v", g)
	}
	// Both functions sit on /b.go:7, so the location row merges their callers.
	loc := rows(rep, ByLocation)["/b.go:7"]
	if len(loc.Callers) != 2 || loc.Callers[0] != (CallerCost{"net/http.serve", 200}) || loc.Callers[1] != (CallerCost{"net/http.read", 100}) {
		t.Errorf("location callers = %+v", loc.Callers)
	}
	for _, dim := range []string{ByPackage, ByModule} {
		for _, g := range rep.Groups[dim] {
			if len(g.Callers) != 0 || g.InlinedBytes != 0 || len(g.InlinedInto) != 0 {
				t.Errorf("%s row %q carries function-level detail: %+v", dim, g.Key, g)
			}
		}
	}
	for _, g := range rep.ByClass {
		if len(g.Callers) != 0 || g.InlinedBytes != 0 {
			t.Errorf("class row %q carries function-level detail: %+v", g.Key, g)
		}
	}
}

func TestCallersAreHeaviestFirstTiesByNameAndCappedAtFive(t *testing.T) {
	callers := func(names []string, bytes []int64) []CallerCost {
		var samples [][][]frameSpec
		var vals [][]int64
		for i, n := range names {
			samples = append(samples, [][]frameSpec{{{"bufio.F", "/f.go"}}, {{n, "/c.go"}}})
			vals = append(vals, []int64{1, bytes[i]})
		}
		rep := report(t, withValues(prof(samples...), vals...), Options{GroupBy: []string{ByFunction}})
		return rows(rep, ByFunction)["bufio.F"].Callers
	}

	got := callers(
		[]string{"net/http.c3", "net/http.c6", "net/http.c1", "net/http.c5", "net/http.c2", "net/http.c4"},
		[]int64{30, 60, 10, 50, 20, 40},
	)
	want := []CallerCost{{"net/http.c6", 60}, {"net/http.c5", 50}, {"net/http.c4", 40}, {"net/http.c3", 30}, {"net/http.c2", 20}}
	if len(got) != len(want) {
		t.Fatalf("callers = %+v, want the 5 heaviest %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("caller %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	got = callers([]string{"net/http.b", "net/http.a"}, []int64{100, 100})
	if len(got) != 2 || got[0].Function != "net/http.a" || got[1].Function != "net/http.b" {
		t.Errorf("equal-cost callers = %+v, want a before b", got)
	}
}

func TestLeafIgnoresLocationsWithoutFunctionsWhenFindingFrameAndCaller(t *testing.T) {
	p := prof([][]frameSpec{{}, {{"bufio.F", "/f.go"}}, {}, {{"net/http.caller", "/c.go"}}})
	noFn := &profile.Location{ID: 9999, Line: []profile.Line{{Function: nil}}}
	p.Location = append(p.Location, noFn)
	locs := p.Sample[0].Location // [empty, F, empty, caller]
	p.Sample[0].Location = []*profile.Location{noFn, locs[0], locs[1], noFn, locs[2], locs[3]}

	rep := report(t, p, Options{GroupBy: []string{ByFunction}})
	g, ok := rows(rep, ByFunction)["bufio.F"]
	if !ok || len(rep.Groups[ByFunction]) != 1 {
		t.Fatalf("rows = %v, want only bufio.F", keysInOrder(rep.Groups[ByFunction]))
	}
	if len(g.Callers) != 1 || g.Callers[0].Function != "net/http.caller" {
		t.Errorf("callers = %+v, want net/http.caller", g.Callers)
	}
}

func TestVendoredStdlibIsStdlibEvenWhenTheResolverDoesNotListIt(t *testing.T) {
	p := prof([][]frameSpec{{{"vendor/golang.org/x/net/http2/hpack.Encode", "/v.go"}}})
	rep := report(t, p, Options{Resolver: testResolver()})
	if g := rows(rep, ByModule)["std"]; g.Bytes != 100 || g.Class != ClassStdlib {
		t.Errorf("std module row = %+v", g)
	}
}

func TestPackageOfStripsGenericArgumentsBeforeLookingForTheSymbol(t *testing.T) {
	if got := PackageOf("[go.shape.int].F"); got != "" {
		t.Errorf("PackageOf = %q, want empty: nothing precedes the type arguments", got)
	}
}

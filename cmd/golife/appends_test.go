package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/pprof/profile"
)

type appendsOut struct {
	Summary struct {
		Appends     int
		InPlace     int `json:"in_place"`
		Replaces    int
		MayReplace  int `json:"may_replace"`
		LoopCarried int `json:"loop_carried_generations"`
	}
	Sites []struct {
		Function string
		Class    string
		Facts    []string
		Eligible []string `json:"eligible_strategies"`
	}
}

func TestAppendsCommandReportsGenerations(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "appendgen")
	out, err := testexec.Command(bin, "appends", "-format=json", "-dir", dir, ".").Output()
	if err != nil {
		t.Fatalf("golife appends: %v", err)
	}
	var rep appendsOut
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if rep.Summary.Appends != len(rep.Sites) || rep.Summary.Appends == 0 {
		t.Fatalf("summary does not match the sites: %+v", rep.Summary)
	}
	if rep.Summary.InPlace+rep.Summary.Replaces+rep.Summary.MayReplace != rep.Summary.Appends {
		t.Errorf("every append must have exactly one class: %+v", rep.Summary)
	}
	if rep.Summary.LoopCarried == 0 {
		t.Error("the loop accumulators must produce loop-carried generations")
	}
	for _, s := range rep.Sites {
		if strings.HasSuffix(s.Function, ".loopAccumulate") {
			found := false
			for _, e := range s.Eligible {
				found = found || e == "growth_reuse"
			}
			if !found {
				t.Errorf("the documented positive candidate lost its growth_reuse eligibility: %+v", s)
			}
		}
	}

	text, err := testexec.Command(bin, "appends", "-dir", dir, ".").Output()
	if err != nil || !strings.Contains(string(text), "golife appends:") || !strings.Contains(string(text), "surviving alias:") {
		t.Fatalf("text report incomplete (%v):\n%s", err, text)
	}
}

func TestAppendsCommandRejectsBadFormat(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	if _, err := testexec.Command(buildGolife(t), "appends", "-format=xml").CombinedOutput(); err == nil {
		t.Fatal("an unknown -format must be rejected")
	}
}

func TestAppendsCommandWeighsByProfile(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "appendgen")
	raw, err := testexec.Command(bin, "appends", "-format=json", "-dir", dir, ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	var rep struct {
		Sites []struct{ Function, Position string }
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	var pos string
	for _, s := range rep.Sites {
		if strings.HasSuffix(s.Function, ".loopAccumulate") {
			pos = s.Position
		}
	}
	i := strings.LastIndex(pos, ":")
	j := strings.LastIndex(pos[:i], ":")
	// Published positions are module-relative; a real profile names files
	// absolutely.
	root, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.IsAbs(pos) {
		t.Fatalf("published position %q is not module-relative", pos)
	}
	file, line := filepath.Join(root, pos[:j]), int64(0)
	for _, c := range pos[j+1 : i] {
		line = line*10 + int64(c-'0')
	}
	prof := &profile.Profile{SampleType: []*profile.ValueType{{Type: "alloc_objects", Unit: "count"}, {Type: "alloc_space", Unit: "bytes"}}}
	grow := &profile.Function{ID: 1, Name: "runtime.growslice", Filename: "runtime/slice.go"}
	user := &profile.Function{ID: 2, Name: "appendgen.loopAccumulate", Filename: file}
	other := &profile.Function{ID: 3, Name: "runtime.makeslice", Filename: "runtime/slice.go"}
	_ = grow
	l2 := &profile.Location{ID: 2, Line: []profile.Line{{Function: user, Line: line}}}
	l3 := &profile.Location{ID: 3, Line: []profile.Line{{Function: other, Line: 1}}}
	prof.Function = []*profile.Function{grow, user, other}
	prof.Location = []*profile.Location{l2, l3}
	prof.Sample = []*profile.Sample{
		{Location: []*profile.Location{l2}, Value: []int64{2, 3000}},
		{Location: []*profile.Location{l3}, Value: []int64{1, 1000}},
	}
	path := filepath.Join(t.TempDir(), "p.pb.gz")
	f, _ := os.Create(path)
	if err := prof.Write(f); err != nil {
		t.Fatal(err)
	}
	f.Close()

	out, err := testexec.Command(bin, "appends", "-profile="+path, "-format=json", "-dir", dir, ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Weighted struct {
			Total   int64            `json:"total_bytes"`
			Growth  int64            `json:"growth_bytes"`
			Matched int64            `json:"matched_bytes"`
			Reuse   int64            `json:"-"`
			Elig    map[string]int64 `json:"eligible_bytes"`
		}
	}
	if err := json.Unmarshal(out, &w); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	g := w.Weighted
	if g.Total != 4000 || g.Growth != 3000 || g.Matched != 3000 || g.Elig["growth_reuse"] != 3000 {
		t.Fatalf("weighted report wrong: %+v", g)
	}
	text, err := testexec.Command(bin, "appends", "-profile="+path, "-dir", dir, ".").Output()
	if err != nil || !strings.Contains(string(text), "75.0% allocated by append growth") {
		t.Fatalf("text report must state the growth share: %v\n%s", err, text)
	}
}

package effects_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func loadFixture(t *testing.T, name string) (*flow.Graph, effects.Summaries) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", name)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	g := flow.Build(prog)
	return g, effects.ComputeAll(g)
}

func summaryFor(t *testing.T, sums effects.Summaries, suffix string) *effects.Summary {
	t.Helper()
	for fn, s := range sums {
		if strings.HasSuffix(fn.String(), suffix) {
			return s
		}
	}
	t.Fatalf("no summary for %s in %v", suffix, sums)
	return nil
}

func TestSummaries(t *testing.T) {
	_, sums := loadFixture(t, "summaries")

	fresh := summaryFor(t, sums, ".fresh")
	if !fresh.ReturnsFresh {
		t.Errorf("fresh: ReturnsFresh=false, want true")
	}

	pass := summaryFor(t, sums, ".passThrough")
	if !pass.ReturnsArgAsResult(0, 0) {
		t.Errorf("passThrough: result0 should derive from arg0, got %+v", pass.ReturnsFromParam)
	}
	if len(pass.Params) == 0 || !pass.Params[0].Returned {
		t.Errorf("passThrough: param0 Returned=false, want true")
	}

	sg := summaryFor(t, sums, ".storeGlobal")
	if len(sg.Params) == 0 || !sg.Params[0].Retained {
		t.Errorf("storeGlobal: param0 Retained=false, want true (global store)")
	}

	spawn := summaryFor(t, sums, ".spawnP")
	if len(spawn.Params) == 0 || !spawn.Params[0].Spawned {
		t.Errorf("spawnP: param0 Spawned=false, want true")
	}

	rb := summaryFor(t, sums, ".readBack")
	if len(rb.Params) == 0 || !rb.Params[0].Read || rb.Params[0].Retained {
		t.Errorf("readBack: param0 = %+v, want Read=true Retained=false", rb.Params)
	}

	rs := summaryFor(t, sums, ".readSlice")
	if len(rs.Params) == 0 || !rs.Params[0].Read || rs.Params[0].Retained {
		t.Errorf("readSlice: param0 = %+v, want Read=true Retained=false", rs.Params)
	}

	ss := summaryFor(t, sums, ".sendSlice")
	if len(ss.Params) == 0 || !ss.Params[0].SentReference {
		t.Errorf("sendSlice: param0 = %+v, want SentReference=true", ss.Params)
	}

	rp := summaryFor(t, sums, ".recP")
	if !rp.ReturnsArgAsResult(0, 0) {
		t.Errorf("recP: result0 should derive from arg0 (recursive base case), got %+v", rp.ReturnsFromParam)
	}
}

func TestDemoSummaries(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "cmd", "demo")
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	g := flow.Build(prog)
	sums := effects.ComputeAll(g)
	build := summaryFor(t, sums, ".build")
	if !build.ReturnsFresh {
		t.Errorf("build: ReturnsFresh=false, want true")
	}
	consume := summaryFor(t, sums, ".consume")
	if len(consume.Params) == 0 || !consume.Params[0].Read || consume.Params[0].Retained {
		t.Errorf("consume: param0 = %+v, want Read=true Retained=false", consume.Params)
	}
}

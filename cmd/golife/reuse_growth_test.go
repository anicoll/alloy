package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"path/filepath"
	"strings"
	"testing"
)

// The growth rewrite through the real binary: the eligible loop is
// transformed, the one that keeps its buffer is rejected with a reason, and
// the rewritten program prints exactly what the original does.
func TestReuseGrowthEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	dir, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "growth_loop"))
	out := t.TempDir()
	raw, err := testexec.Command(bin, "reuse", "-growth", "-format=json", "-out", out, "-dir", dir, ".").Output()
	if err != nil {
		t.Fatalf("golife reuse -growth: %v", err)
	}
	var rep struct {
		Transformed, Rejected int
		Engine                string
		Overlay               string
		Sites                 []struct {
			Function, Reason, Kind, Engine string
			Transformed                    bool
		}
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	by := map[string]int{}
	for i, s := range rep.Sites {
		if s.Kind == "growth" {
			by[s.Function] = i
		}
	}
	rec, keep := rep.Sites[by["record"]], rep.Sites[by["keep"]]
	if !rec.Transformed || rec.Engine != "plan" {
		t.Errorf("record must be transformed under the analysis: %+v", rec)
	}
	if keep.Transformed || keep.Reason == "" {
		t.Errorf("a buffer kept past the iteration must be rejected with a reason: %+v", keep)
	}
	if rep.Overlay == "" {
		t.Fatal("no overlay written")
	}

	run := func(overlay string) string {
		args := []string{"build", "-o", filepath.Join(t.TempDir(), "prog")}
		bout := args[2]
		if overlay != "" {
			args = append(args, "-overlay", overlay)
		}
		cmd := testexec.Command("go", append(args, ".")...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, b)
		}
		b, err := testexec.Command(bout).CombinedOutput()
		if err != nil {
			t.Fatalf("run: %v\n%s", err, b)
		}
		return string(b)
	}
	if a, b := run(""), run(rep.Overlay); a != b || !strings.Contains(a, "[") {
		t.Fatalf("output changed by the rewrite:\n original:  %q\n rewritten: %q", a, b)
	}

	// The plan engine is the only engine: -engine is gone, and
	// -growth without the append analysis declines (see the
	// internal/reuse tests for the no-analysis rejection).
	if err := testexec.Command(bin, "reuse", "-growth", "-engine=legacy", "-dir", dir, ".").Run(); err == nil {
		t.Error("-engine must be rejected: the legacy engine was removed (#118)")
	}
}

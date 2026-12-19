package coverage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

func stage(t *testing.T, p *Pipeline, name string) Weight {
	t.Helper()
	for _, s := range p.Stages {
		if s.Name == name {
			return s.Weight
		}
	}
	t.Fatalf("no stage %q", name)
	return Weight{}
}

func TestPipelineStagesNarrowAndSeparateEvidence(t *testing.T) {
	prog, err := load.Load(load.Options{Patterns: []string{"."}, Dir: filepath.Join("..", "..", "testdata", "reuse_loop_buffer")})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := BuildWithOptions(prog, "test", Options{Pipeline: true, Transform: true})
	if err != nil {
		t.Fatal(err)
	}
	p := rep.Pipeline
	if p == nil {
		t.Fatal("no pipeline")
	}
	order := []string{"baseline", "statically_understood", "lifetime_inferred", "static_obligations_satisfied", "transformation_eligible", "automatically_optimised"}
	prev := stage(t, p, order[0]).Sites
	for _, n := range order[1:] {
		cur := stage(t, p, n).Sites
		if cur > prev {
			t.Errorf("stage %s (%d sites) exceeds its predecessor (%d)", n, cur, prev)
		}
		prev = cur
	}
	if stage(t, p, "automatically_optimised").Sites == 0 {
		t.Error("the loop buffer should be transformed")
	}
	if stage(t, p, "native_observed_static").Sites != 0 {
		t.Error("native evidence must be absent without a native report")
	}
	rejected := 0
	for _, w := range p.Rejections {
		rejected += w.Sites
	}
	if rejected+stage(t, p, "automatically_optimised").Sites != stage(t, p, "baseline").Sites {
		t.Errorf("every baseline site is transformed or has a primary rejection: %+v", p.Rejections)
	}

	// Native observation is a separate row and does not change static ones.
	var id string
	for _, a := range rep.SiteAttributions {
		if a.Category == CategoryTransformed {
			id = a.ID
		}
	}
	data, _ := json.Marshal(map[string]any{"plan_sites": []map[string]string{{"allocation_id": id, "native": "observed_clean"}}})
	nf := filepath.Join(t.TempDir(), "native.json")
	if err := os.WriteFile(nf, data, 0o644); err != nil {
		t.Fatal(err)
	}
	rep2, err := BuildWithOptions(prog, "test", Options{Transform: true, NativePlanPath: nf})
	if err != nil {
		t.Fatal(err)
	}
	if stage(t, rep2.Pipeline, "native_observed_static").Sites != 1 ||
		stage(t, rep2.Pipeline, "static_obligations_satisfied") != stage(t, p, "static_obligations_satisfied") {
		t.Errorf("native row wrong or static row changed: %+v", rep2.Pipeline.Stages)
	}
}

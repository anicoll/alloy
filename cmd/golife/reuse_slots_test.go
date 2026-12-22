package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/internal/testexec"
	"path/filepath"
	"strings"
	"testing"
)

// golife reuse -slots through the real binary: the store whose readers only
// read is transformed, the one whose container is read out by Get is
// rejected with the analysis' reason, and the rewritten program prints what
// the original does.
func TestReuseSlotsEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	dir, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "slot_reuse"))
	out := t.TempDir()
	raw, err := testexec.Command(bin, "reuse", "-slots", "-format=json", "-out", out, "-dir", dir, ".").Output()
	if err != nil {
		t.Fatalf("golife reuse -slots: %v", err)
	}
	var rep struct {
		Overlay string
		Sites   []struct {
			Function, Reason, Kind string
			Transformed            bool
		}
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	by := map[string]int{}
	for i, s := range rep.Sites {
		if s.Kind == "slot" {
			by[s.Function] = i
		}
	}
	put, shared := rep.Sites[by["Put"]], rep.Sites[by["PutShared"]]
	if !put.Transformed {
		t.Errorf("Put must be transformed: %+v", put)
	}
	if shared.Transformed || !strings.Contains(shared.Reason, "reader_returns_alias") {
		t.Errorf("PutShared must be rejected because Get returns the slot: %+v", shared)
	}
	build := func(overlay string) string {
		bout := filepath.Join(t.TempDir(), "prog")
		args := []string{"build", "-o", bout}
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
	if a, b := build(""), build(rep.Overlay); a != b || strings.TrimSpace(a) == "" {
		t.Fatalf("output changed by the rewrite:\n original:  %q\n rewritten: %q", a, b)
	}
	if err := testexec.Command(bin, "reuse", "-slots", "-engine=legacy", "-dir", dir, ".").Run(); err == nil {
		t.Error("-engine must be rejected: the legacy engine was removed (#118)")
	}
}

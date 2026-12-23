package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/internal/testexec"
)

// golife reuse -decisions writes one record per allocation, strategy and
// operation, and changes neither the report nor the rewritten source.
func TestReuseDecisions(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "1") // slot reuse is switched off (docs/research/171)
	bin := buildGolife(t)
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "slot_reuse"))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	file := filepath.Join(tmp, "decisions.jsonl")
	run := func(out string, extra ...string) (string, string) {
		args := append([]string{"reuse", "-slots", "-typed", "-growth", "-regions", "-stack-filter=false", "-format=json", "-out", out, "-dir", dir}, extra...)
		raw, err := testexec.Command(bin, append(args, ".")...).Output()
		if err != nil {
			t.Fatalf("golife %v: %v", args, err)
		}
		src, err := os.ReadFile(filepath.Join(out, "_0_main.go"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(raw), out, "OUT"), string(src)
	}
	rep, src := run(filepath.Join(tmp, "plain"))
	rep2, src2 := run(filepath.Join(tmp, "with"), "-decisions", file)
	if rep != rep2 || src != src2 {
		t.Error("-decisions changed the report or the rewritten source")
	}

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ownership.Record{}
	for line := range bytes.Lines(data) {
		var r ownership.Record
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		key := r.Strategy + " " + r.AllocationID.String() + " " + r.SourcePosition
		if _, dup := got[key]; dup {
			t.Errorf("two records for %s", key)
		}
		got[key] = r
		open := false
		for _, o := range r.Obligations {
			open = open || o.Status == ownership.Open
		}
		if r.Schema != 1 || r.Revision == "" || len(r.Obligations) < 7 || open == (r.Decision == "authorise") {
			t.Errorf("malformed record: %s", line)
		}
	}
	// One slot store is applied and one declined; both keep the make's
	// identity, with the store as the program point.
	put := got["slots (*slotreuse.Cache).Put#alloc1@main.go:10:11 main.go:12:9"]
	if put.Decision != "authorise" || !strings.Contains(put.EmittedDiff, "alloyOld") {
		t.Errorf("Put: %+v", put)
	}
	shared := got["slots (*slotreuse.Shared).PutShared#alloc1@main.go:27:11 main.go:29:9"]
	if shared.Decision != "decline" || shared.EmittedDiff != "" || !strings.Contains(string(data), `"name":"returned","source":"ownership.holder","position":"main.go:32:38"`) {
		t.Errorf("PutShared: %+v", shared)
	}
	if in := got["bytes slotreuse.main#alloc3@main.go:39:13 main.go:39:13"]; in.Decision != "authorise" || in.EmittedDiff == "" || strings.Contains(in.EmittedDiff, "alloyOld") {
		t.Errorf("the byte buffer's diff must be that strategy's alone: %+v", in)
	}
}

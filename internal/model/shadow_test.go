package model_test

import (
	"testing"

	"github.com/anicoll/alloy/internal/model"
)

func codes(rep *model.ShadowReport) []string {
	var out []string
	for _, v := range rep.Violations {
		out = append(out, v.Code)
	}
	return out
}

func shadowHasCode(rep *model.ShadowReport, code string) bool {
	for _, c := range codes(rep) {
		if c == code {
			return true
		}
	}
	return false
}

func findEvent(rep *model.ShadowReport, kind string) *model.ShadowEvent {
	for i := range rep.Events {
		if rep.Events[i].Kind == kind {
			return &rep.Events[i]
		}
	}
	return nil
}

// TestShadowDetectsUseAfterLogicalRelease pins the deliberately
// incorrect lifetime decision: the parent logically releases while
// the spawned reader can still access. Shadow mode must record the
// dynamic identity and name the access after release.
func TestShadowDetectsUseAfterLogicalRelease(t *testing.T) {
	prog := &model.Program{Functions: []model.Func{
		{Name: "main", Instrs: []model.Instr{
			{Op: model.OpAlloc, Name: "v", Pos: "main.go:3"},
			{Op: model.OpSpawn, Callee: "reader", Args: []string{"v"}, Pos: "main.go:4"},
			{Op: model.OpRelease, Ptr: "v", Pos: "main.go:5"},
		}},
		{Name: "reader", Params: []string{"p"}, Instrs: []model.Instr{
			{Op: model.OpRead, Ptr: "p", Pos: "reader.go:2"},
		}},
	}}
	rep := model.ShadowRun(prog, model.Options{})
	if rep.Sound {
		t.Fatalf("shadow: expected unsound report, violations=%v", codes(rep))
	}
	if !shadowHasCode(rep, "use_after_free") {
		t.Fatalf("shadow: codes=%v, want use_after_free", codes(rep))
	}
	alloc := findEvent(rep, "alloc")
	release := findEvent(rep, "release")
	access := findEvent(rep, "access_after_release")
	if alloc == nil || alloc.Pos != "main.go:3" || alloc.Generation == 0 {
		t.Fatalf("shadow: alloc event=%+v", alloc)
	}
	if release == nil || release.Pos != "main.go:5" || release.ObjectID != alloc.ObjectID {
		t.Fatalf("shadow: release event=%+v alloc=%+v", release, alloc)
	}
	if access == nil || access.Pos != "reader.go:2" || access.ObjectID != alloc.ObjectID {
		t.Fatalf("shadow: access event=%+v alloc=%+v", access, alloc)
	}
	v := rep.Violations[0]
	if v.AllocationPos != "main.go:3" || v.ReleasePos != "main.go:5" || v.AccessPos != "reader.go:2" {
		t.Fatalf("shadow: violation positions alloc=%q release=%q access=%q", v.AllocationPos, v.ReleasePos, v.AccessPos)
	}
	if !rep.Complete {
		t.Fatal("shadow: expected complete execution")
	}
}

// TestShadowDetectsDuplicateLogicalRelease pins duplicate proposed
// release detection in shadow mode.
func TestShadowDetectsDuplicateLogicalRelease(t *testing.T) {
	prog := &model.Program{Functions: []model.Func{
		{Name: "main", Instrs: []model.Instr{
			{Op: model.OpAlloc, Name: "v", Pos: "main.go:3"},
			{Op: model.OpRelease, Ptr: "v", Pos: "main.go:4"},
			{Op: model.OpRelease, Ptr: "v", Pos: "main.go:5"},
		}},
	}}
	rep := model.ShadowRun(prog, model.Options{})
	if !shadowHasCode(rep, "double_release") {
		t.Fatalf("shadow: codes=%v, want double_release", codes(rep))
	}
	if findEvent(rep, "duplicate_release") == nil {
		t.Fatalf("shadow: events=%+v, want duplicate_release event", rep.Events)
	}
}

// TestShadowJoinedBorrowClean pins the positive control: a joined
// reader signals before the parent's post-Wait access logical release
// path, so no violation is recorded.
func TestShadowJoinedBorrowClean(t *testing.T) {
	prog := &model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "v", Pos: "main.go:3"},
				{Op: model.OpAdd, Ptr: "wg", Param: 1, Pos: "main.go:4"},
				{Op: model.OpSpawn, Callee: "reader", Args: []string{"v", "wg"}, Pos: "main.go:5"},
				{Op: model.OpWait, Ptr: "wg", Pos: "main.go:6"},
				{Op: model.OpRead, Ptr: "v", Pos: "main.go:7"},
			}},
			{Name: "reader", Params: []string{"p", "wg"}, Instrs: []model.Instr{
				{Op: model.OpRead, Ptr: "p", Pos: "reader.go:2"},
				{Op: model.OpSignal, Ptr: "wg", Pos: "reader.go:3"},
			}},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	rep := model.ShadowRun(prog, model.Options{})
	if !rep.Sound || len(rep.Violations) != 0 {
		t.Fatalf("shadow joined: sound=%v violations=%+v gaps=%v", rep.Sound, rep.Violations, rep.Gaps)
	}
	if findEvent(rep, "access_after_release") != nil {
		t.Fatalf("shadow joined: unexpected access_after_release in %+v", rep.Events)
	}
}

// TestShadowUnsupportedFailsClosed pins coverage-gap reporting: a
// program with unsupported shapes is never a sound shadow report.
func TestShadowUnsupportedFailsClosed(t *testing.T) {
	prog := &model.Program{
		Functions: []model.Func{{Name: "main", Instrs: []model.Instr{
			{Op: model.OpAlloc, Name: "v"},
		}}},
		Unsupported: []string{"main: non-straight-line control flow"},
	}
	rep := model.ShadowRun(prog, model.Options{})
	if rep.Sound {
		t.Fatal("shadow: unsupported program must fail closed")
	}
	if len(rep.Unsupported) == 0 {
		t.Fatal("shadow: expected unsupported coverage gaps")
	}
}

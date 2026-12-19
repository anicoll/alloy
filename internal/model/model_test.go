package model_test

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/model"
)

func run(t *testing.T, prog model.Program) *model.Verdict {
	t.Helper()
	return model.Verify(&prog, model.Options{})
}

func hasCode(v *model.Verdict, code string) bool {
	for _, e := range v.Errors {
		if e.Code == code {
			return true
		}
	}
	return false
}

func traceHas(v *model.Verdict, sub string) bool {
	for _, e := range v.Errors {
		for _, l := range e.Trace {
			if strings.Contains(l, sub) {
				return true
			}
		}
	}
	return false
}

// TestJoinedBorrowSafe pins the positive control: the parent allocates,
// arms a group, spawns a child that reads and signals, waits, and reads
// only after the join. No schedule admits an access after a release.
func TestJoinedBorrowSafe(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "b"},
					{Op: model.OpAdd, Ptr: "wg", Param: 1},
					{Op: model.OpSpawn, Callee: "reader", Args: []string{"b", "wg"}},
					{Op: model.OpWait, Ptr: "wg"},
					{Op: model.OpRead, Ptr: "b"},
				},
			},
			{
				Name:   "reader",
				Params: []string{"p", "wg"},
				Instrs: []model.Instr{
					{Op: model.OpRead, Ptr: "p"},
					{Op: model.OpSignal, Ptr: "wg"},
				},
			},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := run(t, prog)
	if !v.Sound {
		t.Errorf("joined borrow: expected sound verdict, got errors: %+v", v.Errors)
	}
	if len(v.Errors) != 0 {
		t.Errorf("joined borrow: expected no violations, got %+v", v.Errors)
	}
}

// TestReadAfterFree pins the core counterexample: the parent spawns a
// child that reads the object, then releases the object without joining.
// There is an admitted schedule in which the child's read lands after the
// release, so the model must reject the release.
func TestReadAfterFree(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "v"},
					{Op: model.OpSpawn, Callee: "consume", Args: []string{"v"}},
					{Op: model.OpRelease, Ptr: "v"},
				},
			},
			{
				Name:   "consume",
				Params: []string{"p"},
				Instrs: []model.Instr{
					{Op: model.OpRead, Ptr: "p"},
				},
			},
		},
	}
	v := run(t, prog)
	if v.Sound {
		t.Fatal("read-after-free: expected unsound verdict")
	}
	if !hasCode(v, "use_after_free") {
		t.Errorf("read-after-free: expected use_after_free, got %+v", v.Errors)
	}
	if !traceHas(v, "release") {
		t.Errorf("read-after-free: trace should name the release point")
	}
}

// TestDoubleRelease pins the double-release check: releasing the same
// object twice is rejected.
func TestDoubleRelease(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "v"},
					{Op: model.OpRelease, Ptr: "v"},
					{Op: model.OpRelease, Ptr: "v"},
				},
			},
		},
	}
	v := run(t, prog)
	if v.Sound {
		t.Fatal("double release: expected unsound verdict")
	}
	if !hasCode(v, "double_release") {
		t.Errorf("double release: expected double_release, got %+v", v.Errors)
	}
}

// TestReleaseSurvivingAlias pins the surviving-alias check: releasing an
// object while another live name denotes it is rejected.
func TestReleaseSurvivingAlias(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "a"},
					{Op: model.OpAlias, Name: "b", Ptr: "a"},
					{Op: model.OpRelease, Ptr: "a"},
					{Op: model.OpRead, Ptr: "b"},
				},
			},
		},
	}
	v := run(t, prog)
	if v.Sound {
		t.Fatal("release with surviving alias: expected unsound verdict")
	}
	if !hasCode(v, "release_with_aliases") {
		t.Errorf("release with surviving alias: expected release_with_aliases, got %+v", v.Errors)
	}
	if !hasCode(v, "use_after_free") {
		t.Errorf("release with surviving alias: expected use_after_free on the alias read, got %+v", v.Errors)
	}
}

// TestSignalOnUnowned pins the signal-before-arming check: a completion
// signal on an unowned WaitGroup is rejected.
func TestSignalOnUnowned(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpSignal, Ptr: "wg"},
				},
			},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := run(t, prog)
	if v.Sound {
		t.Fatal("signal without obligation: expected unsound verdict")
	}
	if !hasCode(v, "signal_without_obligation") {
		t.Errorf("signal without obligation: expected signal_without_obligation, got %+v", v.Errors)
	}
}

// TestAddInvalidDelta pins the rule that Add must be armed with a strictly
// positive delta.
func TestAddInvalidDelta(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAdd, Ptr: "wg", Param: 0},
				},
			},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := run(t, prog)
	if v.Sound {
		t.Fatal("Add(0): expected unsound verdict")
	}
	if !hasCode(v, "add_invalid_delta") {
		t.Errorf("Add(0): expected add_invalid_delta, got %+v", v.Errors)
	}
}

// TestChannelValueAtTermination pins that a value left in a channel buffer
// when every goroutine has returned is an outstanding obligation: the
// send completed, but no schedule ever discharged it by receiving.
func TestChannelValueAtTermination(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "v"},
					{Op: model.OpSend, Chan: "ch", Ptr: "v"},
				},
			},
		},
		Channels: []model.ChanDecl{{Name: "ch", Cap: 1}},
	}
	v := run(t, prog)
	if v.Sound {
		t.Fatal("unreceived channel value: expected unsound verdict")
	}
	if !hasCode(v, "outstanding_obligation") {
		t.Errorf("unreceived channel value: expected outstanding_obligation, got %+v", v.Errors)
	}
}

// TestUnsupportedFailsClosed pins that a program containing shapes the
// frontend could not model is never reported as sound, even when the
// modelled paths contain no violation.
func TestUnsupportedFailsClosed(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "v"},
				},
			},
		},
		Unsupported: []string{"unsupported control flow"},
	}
	v := run(t, prog)
	if v.Sound {
		t.Fatal("unsupported shape: expected fail-closed verdict")
	}
	if len(v.Unsupported) == 0 {
		t.Error("unsupported shape: expected the unsupported list to be reported")
	}
}

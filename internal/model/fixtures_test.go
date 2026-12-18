package model_test

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/model"
)

// This file contains seeded incorrect lifetime decisions and counterexample
// regression fixtures as required by issue #9 §2. Each test case is designed
// to verify that the model detects a specific violation.

func runProg(t *testing.T, prog model.Program) *model.Verdict {
	t.Helper()
	return model.Verify(&prog, model.Options{})
}

func checkViolation(t *testing.T, v *model.Verdict, code string) {
	t.Helper()
	for _, e := range v.Errors {
		if e.Code == code {
			return
		}
	}
	t.Errorf("expected violation %s, got %+v", code, v.Errors)
}

func checkTrace(t *testing.T, v *model.Verdict, substrings ...string) {
	t.Helper()
	for _, sub := range substrings {
		found := false
		for _, e := range v.Errors {
			for _, l := range e.Trace {
				if strings.Contains(l, sub) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			t.Errorf("expected trace to contain %q, got %+v", sub, v.Errors)
		}
	}
}

// TestReleaseWithBorrows pins the rule that releasing an object while a borrow
// is still outstanding is rejected. This test creates a scenario where an object
// is borrowed (passed to a function) and then released while the borrow is outstanding.
func TestReleaseWithBorrows(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "v"},
					{Op: model.OpBorrow, Name: "p", Ptr: "v"},
					{Op: model.OpRelease, Ptr: "v"},
				},
			},
		},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("release with borrows: expected unsound verdict")
	}
	checkViolation(t, v, "release_with_borrows")
	checkTrace(t, v, "release", "v")
}

// TestAccessUndefined pins the rule that accessing an undefined variable is rejected.
func TestAccessUndefined(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpRead, Ptr: "no_such_var"},
				},
			},
		},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("access undefined: expected unsound verdict")
	}
	checkViolation(t, v, "access_undefined")
	checkTrace(t, v, "no_such_var")
}

// TestAccessNonObject pins the rule that accessing a non-object (a group or channel)
// as if it were an object is rejected. This test creates a scenario where a group
// is borrowed as if it were an object.
func TestAccessNonObject(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpBorrow, Name: "p", Ptr: "wg"},
				},
			},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("access non-object: expected unsound verdict")
	}
	checkViolation(t, v, "borrow_of_non_object")
	checkTrace(t, v, "wg")
}

// TestSendNonObject pins the rule that sending a non-object to a channel is rejected.
func TestSendNonObject(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpSend, Chan: "ch", Ptr: "wg"},
				},
			},
		},
		Groups:   []model.GroupDecl{{Name: "wg"}},
		Channels: []model.ChanDecl{{Name: "ch", Cap: 1}},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("send non-object: expected unsound verdict")
	}
	checkViolation(t, v, "send_non_object")
	checkTrace(t, v, "ch")
}

// TestReceiveUnknownChannel pins the rule that receiving from an unknown channel is rejected.
func TestReceiveUnknownChannel(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpReceive, Name: "v", Chan: "ch"},
				},
			},
		},
		// No channels declared
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("receive unknown channel: expected unsound verdict")
	}
	checkViolation(t, v, "receive_unknown_channel")
	checkTrace(t, v, "ch")
}

// TestSendUnknownChannel pins the rule that sending to an unknown channel is rejected.
func TestSendUnknownChannel(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlloc, Name: "v"},
					{Op: model.OpSend, Chan: "unknown", Ptr: "v"},
				},
			},
		},
		// No channels declared
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("send unknown channel: expected unsound verdict")
	}
	checkViolation(t, v, "send_unknown_channel")
	checkTrace(t, v, "unknown")
}

// TestSignalUnknownGroup pins the rule that signalling an unknown group is rejected.
func TestSignalUnknownGroup(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpSignal, Ptr: "unknown_group"},
				},
			},
		},
		// No groups declared
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("signal unknown group: expected unsound verdict")
	}
	checkViolation(t, v, "signal_unknown_group")
	checkTrace(t, v, "unknown_group")
}

// TestAddUnknownGroup pins the rule that adding to an unknown group is rejected.
func TestAddUnknownGroup(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAdd, Ptr: "unknown_group", Param: 1},
				},
			},
		},
		// No groups declared
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("add unknown group: expected unsound verdict")
	}
	checkViolation(t, v, "add_unknown_group")
	checkTrace(t, v, "unknown_group")
}

// TestReleaseOfNonObject pins the rule that releasing a non-object is rejected.
func TestReleaseOfNonObject(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAdd, Ptr: "wg", Param: 1},
					{Op: model.OpRelease, Ptr: "wg"},
				},
			},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("release of non-object: expected unsound verdict")
	}
	checkViolation(t, v, "release_of_non_object")
	checkTrace(t, v, "wg")
}

// TestMoveNonObject pins the rule that moving a non-object is rejected.
func TestMoveNonObject(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpMove, Name: "dst", Ptr: "src"},
				},
			},
		},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("move of non-object: expected unsound verdict")
	}
	checkViolation(t, v, "move_of_non_object")
	checkTrace(t, v, "src", "dst")
}

// TestBorrowNonObject pins the rule that borrowing a non-object is rejected.
func TestBorrowNonObject(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpBorrow, Name: "p", Ptr: "wg"},
				},
			},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("borrow of non-object: expected unsound verdict")
	}
	checkViolation(t, v, "borrow_of_non_object")
	checkTrace(t, v, "wg")
}

// TestAliasOfNonObject pins the rule that aliasing a non-object is rejected.
func TestAliasOfNonObject(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpAlias, Name: "b", Ptr: "wg"},
				},
			},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("alias of non-object: expected unsound verdict")
	}
	checkViolation(t, v, "alias_of_non_object")
	checkTrace(t, v, "wg")
}

// TestCallUnknown pins the rule that calling an unknown function is rejected.
func TestCallUnknown(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpCall, Callee: "unknown_func"},
				},
			},
		},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("call unknown: expected unsound verdict")
	}
	checkViolation(t, v, "call_unknown")
	checkTrace(t, v, "unknown_func")
}

// TestSpawnUnknown pins the rule that spawning an unknown function is rejected.
func TestSpawnUnknown(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{
			{
				Name:   "main",
				Params: []string{},
				Instrs: []model.Instr{
					{Op: model.OpSpawn, Callee: "unknown_func"},
				},
			},
		},
	}
	v := runProg(t, prog)
	if v.Sound {
		t.Fatal("spawn unknown: expected unsound verdict")
	}
	checkViolation(t, v, "spawn_unknown")
	checkTrace(t, v, "unknown_func")
}
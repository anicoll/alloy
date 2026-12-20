package model_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/model"
)

// Regression tests for the explorer itself (#92: CC-010, FM-003, FM-004,
// VER-002, ARCH-002). They pin the behaviour of the scheduler, not the
// ownership rules.

// unbufferedHandoff: main hands an object to a receiver over a cap-0
// channel, then releases its own name once the receiver has run to the
// end of its body.
func unbufferedHandoff() model.Program {
	return model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "x"},
				{Op: model.OpSpawn, Callee: "recv", Args: []string{"ch"}},
				{Op: model.OpSend, Chan: "ch", Ptr: "x"},
				{Op: model.OpRead, Ptr: "x"},
			}},
			{Name: "recv", Params: []string{"ch"}, Instrs: []model.Instr{
				{Op: model.OpReceive, Chan: "ch", Name: "y"},
				{Op: model.OpRead, Ptr: "y"},
			}},
		},
		Channels: []model.ChanDecl{{Name: "ch", Cap: 0}},
	}
}

// CC-010: an unbuffered send must rendezvous with a receiver instead of
// stalling the exploration while still reporting a complete, sound run.
func TestUnbufferedRendezvousIsExplored(t *testing.T) {
	v := run(t, unbufferedHandoff())
	if !v.Complete {
		t.Fatalf("rendezvous program should be fully explored: %+v", v)
	}
	if !v.Sound || len(v.Errors) != 0 {
		t.Fatalf("handoff is safe, got errors %+v", v.Errors)
	}
	// The receiver's read executes in some schedule: it is a step beyond
	// the spawn and the send (the pre-fix run stopped after 2 steps).
	if v.Bounds.StepsTaken < 4 {
		t.Fatalf("exploration stopped early: steps=%d", v.Bounds.StepsTaken)
	}
}

// CC-010: the same program with a released object after an unbuffered
// handoff reports the same violation as the capacity-1 version, so cap 0
// is no longer vacuous.
func TestUnbufferedFindsSameViolationsAsCapOne(t *testing.T) {
	build := func(c int) model.Program {
		p := unbufferedHandoff()
		p.Channels[0].Cap = c
		// main releases x while the receiver may still read it.
		p.Functions[0].Instrs = append(p.Functions[0].Instrs, model.Instr{Op: model.OpRelease, Ptr: "x"})
		return p
	}
	codes := func(v *model.Verdict) string {
		seen := map[string]bool{}
		for _, e := range v.Errors {
			seen[e.Code] = true
		}
		var out []string
		for c := range seen {
			out = append(out, c)
		}
		return strings.Join(sortStrings(out), ",")
	}
	v0 := run(t, build(0))
	v1 := run(t, build(1))
	if len(v0.Errors) == 0 {
		t.Fatalf("cap 0: expected violations, got none (sound=%v complete=%v bounds=%+v)", v0.Sound, v0.Complete, v0.Bounds)
	}
	if !strings.Contains(codes(v0), "use_after_free") || !strings.Contains(codes(v1), "use_after_free") {
		t.Fatalf("cap0 codes %q, cap1 codes %q: both must find use_after_free", codes(v0), codes(v1))
	}
}

func sortStrings(s []string) []string {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
	return s
}

// CC-010: a send with no receiver anywhere is a deadlock: not sound and
// not reported as a clean run.
func TestUnbufferedSendWithoutReceiverIsDeadlock(t *testing.T) {
	v := run(t, model.Program{
		Functions: []model.Func{{Name: "main", Instrs: []model.Instr{
			{Op: model.OpAlloc, Name: "x"},
			{Op: model.OpSend, Chan: "ch", Ptr: "x"},
		}}},
		Channels: []model.ChanDecl{{Name: "ch", Cap: 0}},
	})
	if v.Sound {
		t.Fatalf("deadlocked send must not be sound: %+v", v)
	}
	checkViolation(t, v, "deadlock")
}

// CC-010: two receivers, one sender: every choice of receiver is explored.
func TestUnbufferedExploresEveryReceiver(t *testing.T) {
	v := run(t, model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "x"},
				{Op: model.OpSpawn, Callee: "a", Args: []string{"ch"}},
				{Op: model.OpSpawn, Callee: "b", Args: []string{"ch"}},
				{Op: model.OpSend, Chan: "ch", Ptr: "x"},
				{Op: model.OpSend, Chan: "ch", Ptr: "x"},
			}},
			{Name: "a", Params: []string{"ch"}, Instrs: []model.Instr{{Op: model.OpReceive, Chan: "ch", Name: "y"}, {Op: model.OpRead, Ptr: "y"}}},
			{Name: "b", Params: []string{"ch"}, Instrs: []model.Instr{{Op: model.OpReceive, Chan: "ch", Name: "z"}, {Op: model.OpRead, Ptr: "z"}}},
		},
		Channels: []model.ChanDecl{{Name: "ch", Cap: 0}},
	})
	if !v.Complete || len(v.Errors) != 0 {
		t.Fatalf("two receivers, two sends: want complete and clean, got complete=%v errors=%+v", v.Complete, v.Errors)
	}
}

// FM-003: exploring one schedule must not change the object state seen by
// a sibling schedule. The join-then-release program is safe in every
// schedule and must report nothing.
func TestSnapshotDoesNotLeakObjectState(t *testing.T) {
	v := run(t, model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "a"},
				{Op: model.OpAdd, Ptr: "wg", Param: 1},
				{Op: model.OpSpawn, Callee: "w", Args: []string{"a", "wg"}},
				{Op: model.OpWait, Ptr: "wg"},
				{Op: model.OpRelease, Ptr: "a"},
			}},
			{Name: "w", Params: []string{"p", "wg"}, Instrs: []model.Instr{
				{Op: model.OpRead, Ptr: "p"},
				{Op: model.OpSignal, Ptr: "wg"},
			}},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	})
	// The child's frame still names the object when main releases it, so
	// the model reports the surviving alias on the release; what must NOT
	// appear is a double release or a use after free from another schedule.
	for _, e := range v.Errors {
		if e.Code == "double_release" || e.Code == "use_after_free" {
			t.Fatalf("state leaked across schedules: %+v", e)
		}
	}
}

// FM-003: the spawn-empty-child program reported a double_release because
// the release in one schedule leaked into the child's view in another.
func TestSnapshotDoesNotLeakIntoChannelBuffers(t *testing.T) {
	v := run(t, model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "a"},
				{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
				{Op: model.OpRelease, Ptr: "a"},
			}},
			{Name: "w", Params: []string{"p"}},
		},
	})
	for _, e := range v.Errors {
		if e.Code == "double_release" {
			t.Fatalf("spurious double release from leaked state: %+v", e)
		}
	}
}

// FM-003: violation traces are replayable: a violation found after
// backtracking contains only the steps of its own schedule.
func TestViolationTraceIsPerSchedule(t *testing.T) {
	v := run(t, model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "a"},
				{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
				{Op: model.OpRelease, Ptr: "a"},
			}},
			{Name: "w", Params: []string{"p"}, Instrs: []model.Instr{{Op: model.OpRead, Ptr: "p"}}},
		},
	})
	if len(v.Errors) == 0 {
		t.Fatal("expected violations")
	}
	for _, e := range v.Errors {
		rel := 0
		for _, l := range e.Trace {
			if strings.Contains(l, "release #") {
				rel++
			}
		}
		if rel > 1 {
			t.Fatalf("trace mixes schedules (%d releases): %v", rel, e.Trace)
		}
	}
}

func allocsThenSpawn(extra int) model.Program {
	main := []model.Instr{{Op: model.OpAlloc, Name: "a"}}
	for i := 0; i < extra; i++ {
		main = append(main, model.Instr{Op: model.OpAlloc, Name: fmt.Sprintf("t%d", i)})
	}
	main = append(main,
		model.Instr{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
		model.Instr{Op: model.OpRelease, Ptr: "a"})
	return model.Program{Functions: []model.Func{
		{Name: "main", Instrs: main},
		{Name: "w", Params: []string{"p"}, Instrs: []model.Instr{{Op: model.OpRead, Ptr: "p"}}},
	}}
}

// FM-004: the goroutine bound counts goroutines, not object identities.
func TestGoroutineBoundIgnoresObjectIDs(t *testing.T) {
	for _, extra := range []int{0, 1, 2, 3, 10} {
		v := run(t, allocsThenSpawn(extra))
		if len(v.Errors) == 0 || v.Sound {
			t.Fatalf("allocs=%d: the release-while-child-reads violation must be found (sound=%v complete=%v errors=%d)", 1+extra, v.Sound, v.Complete, len(v.Errors))
		}
		if !v.Complete {
			t.Fatalf("allocs=%d: object ids must not consume the goroutine bound", 1+extra)
		}
	}
}

// FM-004: a spawn that exceeds the goroutine bound is never dropped
// silently: the run is neither sound nor complete and says why.
func TestSpawnBeyondBoundIsReported(t *testing.T) {
	main := []model.Instr{{Op: model.OpAlloc, Name: "a"}}
	for i := 0; i < 6; i++ {
		main = append(main, model.Instr{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}})
	}
	v := run(t, model.Program{Functions: []model.Func{
		{Name: "main", Instrs: main},
		{Name: "w", Params: []string{"p"}, Instrs: []model.Instr{{Op: model.OpRead, Ptr: "p"}}},
	}})
	if v.Sound || v.Complete {
		t.Fatalf("spawn beyond MaxGoroutines: sound=%v complete=%v, want both false", v.Sound, v.Complete)
	}
	if !hasBound(v, "max_goroutines") {
		t.Fatalf("incomplete verdict must name the exhausted bound, got %+v", v.Truncated)
	}
}

func hasBound(v *model.Verdict, name string) bool {
	for _, b := range v.Truncated {
		if strings.Contains(b, name) {
			return true
		}
	}
	return false
}

// VER-002: two calls to one helper from one caller reach the same top
// frame; the caller frame must be part of the state or the second call's
// continuation is pruned and the violation lost.
func TestStateHashIncludesCallerFrames(t *testing.T) {
	v := run(t, model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "b"},
				{Op: model.OpCall, Callee: "touch", Args: []string{"b"}},
				{Op: model.OpCall, Callee: "touch", Args: []string{"b"}},
				{Op: model.OpSpawn, Callee: "reader", Args: []string{"b"}},
				{Op: model.OpRelease, Ptr: "b"},
			}},
			{Name: "touch", Params: []string{"p"}, Instrs: []model.Instr{{Op: model.OpRead, Ptr: "p"}}},
			{Name: "reader", Params: []string{"p"}, Instrs: []model.Instr{{Op: model.OpRead, Ptr: "p"}}},
		},
	})
	if v.Sound || len(v.Errors) == 0 {
		t.Fatalf("release while the reader is live must be found after two helper calls: %+v", v)
	}
}

// ARCH-002: MaxSteps bounds one schedule, not the whole exploration.
func TestMaxStepsIsPerSchedule(t *testing.T) {
	reads := func(n int) []model.Instr {
		out := []model.Instr{}
		for i := 0; i < n; i++ {
			out = append(out, model.Instr{Op: model.OpRead, Ptr: "p"})
		}
		return out
	}
	prog := model.Program{Functions: []model.Func{
		{Name: "main", Instrs: append([]model.Instr{
			{Op: model.OpAlloc, Name: "a"},
			{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
			{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
		}, func() []model.Instr {
			r := reads(5)
			for i := range r {
				r[i].Ptr = "a"
			}
			return r
		}()...)},
		{Name: "w", Params: []string{"p"}, Instrs: reads(5)},
	}}
	// Longest schedule is 3 + 5 + 5 + 5 steps plus returns; the whole
	// exploration is far larger than 40 steps.
	v := model.Verify(&prog, model.Options{MaxSteps: 40})
	if !v.Complete {
		t.Fatalf("each schedule is shorter than MaxSteps: want complete, got %+v", v)
	}
	v = model.Verify(&prog, model.Options{MaxSteps: 8})
	if v.Complete || !hasBound(v, "max_steps") {
		t.Fatalf("schedules longer than MaxSteps must be incomplete and say so: %+v", v)
	}
}

// ARCH-002: MaxAlloc is enforced per schedule.
func TestMaxAllocIsEnforced(t *testing.T) {
	prog := allocsThenSpawn(10)
	v := model.Verify(&prog, model.Options{MaxAlloc: 3})
	if v.Complete || v.Sound || !hasBound(v, "max_alloc") {
		t.Fatalf("exceeding MaxAlloc must be incomplete: %+v", v)
	}
}

// ARCH-002: MaxChannelDepth is enforced: a channel declared deeper than the
// bound is reported as incomplete rather than silently accepted.
func TestMaxChannelDepthIsEnforced(t *testing.T) {
	prog := model.Program{
		Functions: []model.Func{{Name: "main", Instrs: []model.Instr{
			{Op: model.OpAlloc, Name: "x"},
			{Op: model.OpSend, Chan: "ch", Ptr: "x"},
			{Op: model.OpSend, Chan: "ch", Ptr: "x"},
			{Op: model.OpSend, Chan: "ch", Ptr: "x"},
		}}},
		Channels: []model.ChanDecl{{Name: "ch", Cap: 3}},
	}
	v := model.Verify(&prog, model.Options{MaxChannelDepth: 1})
	if v.Complete || !hasBound(v, "max_channel_depth") {
		t.Fatalf("channel cap 3 over MaxChannelDepth 1 must be incomplete: %+v", v)
	}
	v = model.Verify(&prog, model.Options{MaxChannelDepth: 3})
	if hasBound(v, "max_channel_depth") {
		t.Fatalf("channel cap within bound must not be flagged: %+v", v.Truncated)
	}
}

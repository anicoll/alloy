// FM-003: internal/model.Verify reports double_release/use_after_free on a
// program that is safe in every schedule, because world.snapshot/restore
// (internal/model/machine.go:154-196) copies Objects into w.objs but frames and
// channel buffers keep pointers to the ORIGINAL Objects, so mutations made while
// exploring one schedule are not undone when the scheduler backtracks.
//
//	go run ./docs/audit/testdata/FM-003
package main

import (
	"fmt"

	"github.com/anicoll/alloy/internal/model"
)

func main() {
	// main: a := alloc; go w(a) ; (nothing else)  -- w reads p and returns.
	// main then releases nothing; so only the spawn itself is explored.
	// Safe variant: a is released only AFTER the child is joined.
	prog := &model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "a"},
				{Op: model.OpAdd, Ptr: "wg", Param: 1},
				{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
				{Op: model.OpWait, Ptr: "wg"},
				{Op: model.OpRelease, Ptr: "a"},
			}},
			{Name: "w", Params: []string{"p"}, Instrs: []model.Instr{
				{Op: model.OpRead, Ptr: "p"},
				{Op: model.OpSignal, Ptr: "wg"},
			}},
		},
		Groups: []model.GroupDecl{{Name: "wg"}},
	}
	v := model.Verify(prog, model.Options{})
	fmt.Printf("join-then-release: sound=%v complete=%v errors=%d\n", v.Sound, v.Complete, len(v.Errors))

	// Release in main with an EMPTY child: the only schedule difference is
	// whether the child's return runs before or after main's release.
	prog2 := &model.Program{
		Functions: []model.Func{
			{Name: "main", Instrs: []model.Instr{
				{Op: model.OpAlloc, Name: "a"},
				{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
				{Op: model.OpRelease, Ptr: "a"},
			}},
			{Name: "w", Params: []string{"p"}},
		},
	}
	v2 := model.Verify(prog2, model.Options{})
	for _, e := range v2.Errors {
		fmt.Println("spawn-empty-child:", e.Code, e.Msg)
	}
}

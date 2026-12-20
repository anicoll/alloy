// FM-004: model.Options.MaxGoroutines (default 4) is compared against an ID
// drawn from the counter shared with object identities
// (internal/model/machine_ops.go:150-156, machine.go:70-98), so 3 allocations
// make the first spawn "exceed" the goroutine bound: the child is silently not
// started (Complete=false) and its UAF is not explored.
//
//	go run ./docs/audit/testdata/FM-004
package main

import (
	"fmt"

	"github.com/anicoll/alloy/internal/model"
)

func prog(extraAllocs int) *model.Program {
	main := []model.Instr{{Op: model.OpAlloc, Name: "a"}}
	for i := 0; i < extraAllocs; i++ {
		main = append(main, model.Instr{Op: model.OpAlloc, Name: fmt.Sprintf("t%d", i)})
	}
	main = append(main,
		model.Instr{Op: model.OpSpawn, Callee: "w", Args: []string{"a"}},
		model.Instr{Op: model.OpRelease, Ptr: "a"})
	return &model.Program{Functions: []model.Func{
		{Name: "main", Instrs: main},
		{Name: "w", Params: []string{"p"}, Instrs: []model.Instr{{Op: model.OpRead, Ptr: "p"}}},
	}}
}

func main() {
	for _, k := range []int{0, 1, 2, 3} {
		v := model.Verify(prog(k), model.Options{})
		fmt.Printf("allocs=%d sound=%v complete=%v errors=%d\n", 1+k, v.Sound, v.Complete, len(v.Errors))
	}
}

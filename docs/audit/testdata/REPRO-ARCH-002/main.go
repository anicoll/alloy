// Command REPRO-ARCH-002 shows that the model checker's MaxAlloc and
// MaxChannelDepth are reported in Bounds but never enforced, and that MaxSteps
// (documented "per schedule") is a cumulative budget over the whole exploration.
//
//	GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-ARCH-002
package main

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/model/frontend"
)

func verdict(src string, o model.Options) *model.Verdict {
	prog, _ := frontend.Translate(map[string]string{"main.go": src})
	if len(prog.Unsupported) > 0 {
		fmt.Println("  (unsupported by frontend:", prog.Unsupported, ")")
	}
	v := model.Verify(prog, o)
	return v
}

func main() {
	// 1. Eight tracked allocations (MaxAlloc limit set to 1) and a channel of
	// capacity 6 (MaxChannelDepth set to 1). Neither limit is consulted.
	var sb strings.Builder
	sb.WriteString("package main\n\nfunc main() {\n\tch := make(chan int, 6)\n")
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&sb, "\tb%d := make([]byte, 4)\n\t_ = b%d[0]\n", i, i)
	}
	sb.WriteString("\tch <- 1\n\tch <- 2\n\tch <- 3\n\tch <- 4\n\tch <- 5\n\tch <- 6\n}\n")
	big := verdict(sb.String(), model.Options{MaxAlloc: 1, MaxChannelDepth: 1})
	def := verdict(sb.String(), model.Options{})
	fmt.Printf("MaxAlloc=1, MaxChannelDepth=1: sound=%v complete=%v bounds=%+v\n", big.Sound, big.Complete, big.Bounds)
	fmt.Printf("defaults                     : sound=%v complete=%v bounds=%+v\n", def.Sound, def.Complete, def.Bounds)

	// 2. MaxSteps is documented "per schedule" but m.steps is never restored on backtrack:
	// a program whose every schedule is short still hits the limit once the exploration is large.
	src := "package main\n\nfunc w(p []byte, wg *sync.WaitGroup) {\n\t_ = p[0]\n\t_ = p[1]\n\t_ = p[2]\n\twg.Done()\n}\n\nfunc main() {\n\tb := make([]byte, 4)\n\tvar wg sync.WaitGroup\n\twg.Add(2)\n\tgo w(b, &wg)\n\tgo w(b, &wg)\n\twg.Wait()\n\t_ = b[0]\n}\n"
	src = strings.Replace(src, "package main\n", "package main\n\nimport \"sync\"\n", 1)
	{
		prog, _ := frontend.Translate(map[string]string{"main.go": src})
		sr := model.ShadowRun(prog, model.Options{MaxGoroutines: 1000})
		fmt.Printf("one deterministic schedule of the same program: %d steps\n", sr.Steps)
	}
	for _, ms := range []int{2000, 100, 40, 20, 12} {
		v := verdict(src, model.Options{MaxSteps: ms, MaxGoroutines: 1000})
		fmt.Printf("MaxSteps=%-4d: complete=%-5v steps_taken=%d schedules=%d errs=%d\n", ms, v.Complete, v.Bounds.StepsTaken, v.Bounds.Schedules, len(v.Errors))
	}
}

func init() {
	// 3. MaxGoroutines (default 4) is compared with a counter that object identities share:
	// one spawned goroutine plus enough allocations is reported incomplete.
	for n := 0; n <= 4; n++ {
		var sb strings.Builder
		sb.WriteString("package main\n\nfunc w(p []byte) { _ = p[0] }\n\nfunc main() {\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&sb, "\tb%d := make([]byte, 4)\n\t_ = b%d[0]\n", i, i)
		}
		sb.WriteString("\tc := make([]byte, 4)\n\tgo w(c)\n}\n")
		v := verdict(sb.String(), model.Options{})
		fmt.Printf("1 goroutine + %d earlier allocations, MaxGoroutines=4: complete=%v steps=%d\n", n, v.Complete, v.Bounds.StepsTaken)
	}
}

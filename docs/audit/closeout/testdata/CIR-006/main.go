// CIR-006: difftest.Harness with AllowExit=true compares a stock run and a
// poisoned run by output text. A timeout kill becomes the text "EXIT:signal:
// killed", so two runs that both hang compare equal and Check reports no
// mismatch (the oracle reads "no violation"), with Err empty.
//
// Run from the repo root:  go run ./docs/audit/closeout/testdata/CIR-006 <golife-binary>
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/anicoll/alloy/internal/audit/difftest"
)

const hang = `package main

import "fmt"

func main() {
	b := make([]byte, 64)
	b[0] = 7
	fmt.Println(b[0])
	for i := 0; i >= 0; i++ {
	}
}
`

func main() {
	work, _ := os.MkdirTemp("", "cir003-")
	defer os.RemoveAll(work)
	for _, allow := range []bool{false, true} {
		h := &difftest.Harness{Golife: os.Args[1], Timeout: 2 * time.Second, Reps: 2, AllowExit: allow}
		r := h.Check(context.Background(), work, hang)
		fmt.Printf("AllowExit=%v: Err=%q Candidates=%d Poisoned=%d Mismatch=%v StockOut=%q PoisonedOut=%q\n",
			allow, r.Err, r.Candidates, r.Poisoned, r.Mismatch, r.StockOut, r.PoisonedOut)
	}
}

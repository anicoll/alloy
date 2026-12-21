package main

import (
	"time"

	opq "github.com/anicoll/alloy/docs/audit/closeout/testdata/NATIVE-OPAQUE-001/helper"
)

// Correct program whose only ordering edge is an uninstrumented send: the
// run-time backstop (a receive with no stamped send) reports a gap.
func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 1)
	go func() {
		_ = kb[0]
		opq.Send(done)
	}()
	time.Sleep(100 * time.Millisecond)
	<-done
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}

package difftest

import (
	"context"
	"strings"
	"testing"
	"time"
)

// CIR-006: two runs that both hang must never compare equal. A timeout is an
// Err, not an output string, whatever AllowExit says.
func TestHarnessTimeoutIsAnError(t *testing.T) {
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
	for _, allow := range []bool{false, true} {
		h := &Harness{Golife: golifeBin, Timeout: 2 * time.Second, Reps: 2, AllowExit: allow}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		r := h.Check(ctx, t.TempDir(), hang)
		cancel()
		if r.Err == "" {
			t.Errorf("AllowExit=%v: Err is empty after two hanging runs (Mismatch=%v StockOut=%q)", allow, r.Mismatch, r.StockOut)
			continue
		}
		if !strings.Contains(r.Err, "timed out") {
			t.Errorf("AllowExit=%v: Err = %q, want it to name the timeout", allow, r.Err)
		}
	}
}

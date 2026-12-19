package main

import (
	"testing"

	"github.com/anicoll/alloy/bench/internal/measure"
)

// All process variants must agree on the checksum over the same corpus.
func TestModesAgree(t *testing.T) {
	msgs := buildMessages(500, 3)
	sum := func(f func([][]byte)) uint64 {
		measure.Reset()
		f(msgs)
		return measure.Sum()
	}
	a := sum(process)
	b := sum(processHand)
	if a == 0 || a != b {
		t.Fatalf("checksum contributions differ: %d vs %d", a, b)
	}
}

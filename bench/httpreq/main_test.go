package main

import (
	"testing"

	"github.com/anicoll/alloy/bench/internal/measure"
)

func TestModesAgree(t *testing.T) {
	reqs := buildRequests(40, 2)
	sum := func(f func([][]byte)) uint64 { measure.Reset(); f(reqs); return measure.Sum() }
	if a, b := sum(handle), sum(handleHand); a == 0 || a != b {
		t.Fatalf("checksums differ: %d vs %d", a, b)
	}
}

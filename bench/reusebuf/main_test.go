package main

import "testing"

// All process variants must agree on the checksum over the same corpus.
func TestModesAgree(t *testing.T) {
	msgs := buildMessages(500, 3)
	sum := func(f func([][]byte)) uint64 {
		checksum = 0
		f(msgs)
		return checksum
	}
	if a, b := sum(process), sum(processHand); a != b {
		t.Fatalf("checksums differ: %d vs %d", a, b)
	}
}

package lib

import "testing"

var kept []byte

func (sink) put(v []byte) int {
	if kept == nil {
		kept = v
	}
	return tally(v)
}

func TestRun(t *testing.T) {
	got := run([]int{12, 9, 12, 12})*1000000 + tally(kept)
	if got != 10345001540 {
		t.Fatalf("got %d, want %d", got, 10345001540)
	}
}

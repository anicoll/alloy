package lib

import "testing"

type other struct{ quiet }

var kept *rec

func (*other) put(v *rec) int {
	if kept == nil {
		kept = v
	}
	return tally(v)
}

var _ = (*other).put

func TestRun(t *testing.T) {
	got := run([]int{5, 3, 7, 6})*100000 + tally(kept)
	if got != 102700000 {
		t.Fatalf("got %d, want %d", got, 102700000)
	}
}

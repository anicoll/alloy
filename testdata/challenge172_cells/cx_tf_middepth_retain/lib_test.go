package lib

import "testing"

var kept *rec

func (*middle) put(v *rec) int {
	if kept == nil {
		kept = v
	}
	return tally(v)
}

func TestRun(t *testing.T) {
	got := run([]int{5, 3, 7, 6})*100000 + tally(kept)
	if got != 102701005 {
		t.Fatalf("got %d, want %d", got, 102701005)
	}
}

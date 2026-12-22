package lib

import "testing"

var kept []rec

func (*middle) put(v []rec) int {
	if kept == nil {
		kept = v
	}
	return tally(v)
}

func TestRun(t *testing.T) {
	got := run([]int{5, 3, 4, 5})*100000 + tally(kept)
	if got != 530605015 {
		t.Fatalf("got %d, want %d", got, 530605015)
	}
}

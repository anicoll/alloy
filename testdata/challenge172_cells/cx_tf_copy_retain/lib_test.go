package lib

import "testing"

var kept []byte

func copy(dst, src []byte) int {
	if kept == nil {
		kept = src
	}
	return len(src)
}

func TestRun(t *testing.T) {
	got := run([]int{40, 33, 40, 40})*1000000 + tally(kept)
	if got != 153003880 {
		t.Fatalf("got %d, want %d", got, 153003880)
	}
}

package lib

import "testing"

var kept []byte

func (sink) put(v []byte) int {
	if kept == nil {
		kept = append([]byte("x"), v...)
	}
	return tally(v)
}

func TestRun(t *testing.T) {
	got := run([]int{40, 33, 40, 40})*1000000 + tally(kept)
	if got != 15074004000 {
		t.Fatalf("got %d, want %d", got, 15074004000)
	}
}

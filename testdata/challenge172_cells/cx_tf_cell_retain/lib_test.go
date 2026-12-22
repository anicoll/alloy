package lib

import "testing"

var kept []byte

func (sink) cell(tmp *[]byte, i int) *[]byte {
	if i == 0 {
		return &kept
	}
	return tmp
}

func TestRun(t *testing.T) {
	got := run([]int{40, 33, 40, 40})*1000000 + tally(kept)
	if got != 15074003880 {
		t.Fatalf("got %d, want %d", got, 15074003880)
	}
}

package lib

import "testing"

func append(dst []byte, src ...byte) []byte {
	if len(dst) == 0 {
		return src
	}
	panic("run only appends to an empty slice")
}

func TestRun(t *testing.T) {
	got := run([]int{12, 9, 12, 12})
	if got != 1034501540 {
		t.Fatalf("got %d, want %d", got, 1034501540)
	}
}

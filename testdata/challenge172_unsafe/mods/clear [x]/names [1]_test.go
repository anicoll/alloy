package main

import "testing"

// clear hides the builtin in this package's tests.
func clear(b []byte) { cleared = append(cleared, len(b)) }

var cleared []int

func TestFresh(t *testing.T) {
	clear(nil)
	if got := run([]int{48, 40, 33, 48}); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
	if len(cleared) != 1 {
		t.Fatalf("got %d calls, want 1", len(cleared))
	}
}

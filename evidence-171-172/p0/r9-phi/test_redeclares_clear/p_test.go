package p

import "testing"

func clear(b []*int) {} // a test helper

func TestSum(t *testing.T) {
	clear(nil)
	if got := Sum(8); got != 0 {
		t.Errorf("Sum = %d, want 0", got)
	}
}

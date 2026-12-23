package p

import "testing"

func cap(b []byte) int { return 1 << 20 }

func TestSum(t *testing.T) {
	if got := Sum(8) + cap(nil); got != 6+1<<20 {
		t.Errorf("Sum = %d, want 6", got)
	}
}

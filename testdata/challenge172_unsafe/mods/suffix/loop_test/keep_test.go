package loop

import "testing"

type keeper struct{ first []byte }

func (k *keeper) Take(b []byte) {
	if k.first == nil {
		k.first = b
	}
}

func TestKeep(t *testing.T) {
	k := &keeper{}
	Run(k, []int{48, 40, 33, 48})
	if got := string(k.first[:3]); got != "aaa" {
		t.Fatalf("got %s, want aaa", got)
	}
}

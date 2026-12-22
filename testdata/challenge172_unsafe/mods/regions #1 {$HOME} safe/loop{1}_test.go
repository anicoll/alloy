package main

import "testing"

type keeper struct{ first [3]byte }

func (k *keeper) take(_, b []byte) {
	if k.first[0] == 0 {
		copy(k.first[:], b)
	}
}

func TestKeep(t *testing.T) {
	k := &keeper{}
	run(k, []int{48, 40, 33, 48})
	if got := string(k.first[:]); got != "aaa" {
		t.Fatalf("got %s, want aaa", got)
	}
}

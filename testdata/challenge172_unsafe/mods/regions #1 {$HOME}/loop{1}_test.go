package main

import "testing"

type keeper struct{ first []byte }

func (k *keeper) take(_, b []byte) {
	if k.first == nil {
		k.first = b
	}
}

func TestKeep(t *testing.T) {
	k := &keeper{}
	run(k, []int{48, 40, 33, 48})
	if got := string(k.first[:3]); got != "aaa" {
		t.Fatalf("got %s, want aaa", got)
	}
}

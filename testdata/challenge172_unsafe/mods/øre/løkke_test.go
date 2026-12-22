package main

import "testing"

type keeper struct{ first []byte }

func (k *keeper) take(b []byte) {
	if k.first == nil {
		k.first = b
	}
}

func TestKeep(t *testing.T) {
	k := &keeper{}
	run(k, []string{"abcdefgh", "ijklmnop", "qrst"})
	if got := string(k.first[:3]); got != "a.b" {
		t.Fatalf("got %s, want a.b", got)
	}
}

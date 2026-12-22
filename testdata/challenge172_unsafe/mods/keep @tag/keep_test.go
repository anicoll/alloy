//go:build extra

package main

import "testing"

func TestKeep(t *testing.T) {
	run(&meter{}, []int{48, 40, 33, 48})
	if got := string(first[:3]); got != "aaa" {
		t.Fatalf("got %s, want aaa", got)
	}
}

package main

import "testing"

var first []byte

// take hides base.take in this build, so the same call in run comes here.
func (m *meter) take(p []byte) {
	m.base.take(p)
	if first == nil {
		first = p
	}
}

func TestKeep(t *testing.T) {
	run(&meter{}, []string{"abcdefgh", "ijklmnop", "qrst"})
	if got := string(first[:3]); got != "a.b" {
		t.Fatalf("got %s, want a.b", got)
	}
}

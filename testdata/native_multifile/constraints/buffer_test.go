package main

import "testing"

func TestBuffer(t *testing.T) {
	if len(newBuffer()) != 8 {
		t.Fatal("wrong length")
	}
}

package main

import "testing"

type src interface{ get() []byte }
type th[T any] struct{}

func (th[T]) get() []byte { return g[0] }

func TestX(t *testing.T) {
	var s src = th[int]{}
	gput(0, []byte("aaaa"))
	old := s.get()
	gput(0, []byte("bbbb"))
	if string(old) != "aaaa" {
		t.Fatal(string(old))
	}
}

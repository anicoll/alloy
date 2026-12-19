package main

import (
	ok "example.com/processor_ok"
	"example.com/storage"
)

type discard struct{}

func (discard) Write(b []byte) int { return len(b) }

func process(n int) int {
	a, b := storage.Split(pairBytes(n))
	_ = b
	c := storage.Clone(a)
	h := &storage.Holder{}
	h.Put(c)
	return ok.Emit(discard{}, h.Bytes())
}

func main() { println(process(8)) }

func pairBytes(n int) []byte {
	p, _ := storage.Pair(n)
	return p
}

package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
)

type rec struct{ data []byte }

type enc struct{ pool sync.Pool }

func (e *enc) get() *rec {
	if r, ok := e.pool.Get().(*rec); ok {
		return r
	}
	return &rec{data: make([]byte, 0, 64)}
}

func (e *enc) put(r *rec) { e.pool.Put(r) }

func (e *enc) encode(s string) []byte {
	r := e.get()
	defer e.put(r)
	r.data = append(r.data[:0], s...)
	return r.data[:3] // want returned_after_put
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	e := &enc{}
	x := e.encode("alice")
	y := e.encode("bob")
	fmt.Println(string(x), string(y))
}

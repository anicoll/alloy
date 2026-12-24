package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
)

type rec struct{ data []byte }

var pool = sync.Pool{New: func() any { return &rec{data: make([]byte, 0, 64)} }}

func get() *rec {
	r := pool.Get().(*rec)
	r.data = r.data[:0]
	return r
}

func release(r *rec) { pool.Put(r) }

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	r := get()
	r.data = append(r.data, "alice"...)
	first := &r.data[0]
	release(r)
	s := get()
	s.data = append(s.data, "bob"...)
	*first = 'X' // want use_after_put
	fmt.Println(string(s.data))
}

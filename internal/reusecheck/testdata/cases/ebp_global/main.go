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

var last *rec

func handle(s string) {
	r := get()
	r.data = append(r.data, s...)
	last = r // want escaped_before_put
	pool.Put(r)
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	handle("alice")
	r := get()
	r.data = append(r.data, "bob"...)
	fmt.Println(string(last.data))
}

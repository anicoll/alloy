package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
)

var pool = sync.Pool{New: func() any {
	b := make([]byte, 0, 64)
	return &b
}}

func get() *[]byte {
	p := pool.Get().(*[]byte)
	*p = (*p)[:0]
	return p
}

func handle(name string, fail bool) {
	p := get()
	*p = append(*p, name...)
	if fail {
		fmt.Println(string(*p))
		pool.Put(p)
		return
	}
	q := get()
	*q = append(*q, "other"...)
	fmt.Println(string(*p))
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	handle("alice", true)
}

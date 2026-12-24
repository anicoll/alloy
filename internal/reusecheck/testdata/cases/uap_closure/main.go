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
func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	p := get()
	*p = append(*p, "alice"...)
	show := func() { fmt.Println(string(*p)) }
	pool.Put(p)
	q := get()
	*q = append(*q, "bob"...)
	show() // want use_after_put
}

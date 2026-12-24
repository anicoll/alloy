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

func skip(b []byte) []byte { return b[1:] }

func render(s string) []byte {
	p := get()
	defer pool.Put(p)
	*p = append(*p, s...)
	return skip(*p) // want returned_after_put
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	x := render("#alice")
	y := render("#bob")
	fmt.Println(string(x), string(y))
}

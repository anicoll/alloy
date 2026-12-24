package main

import (
	"bytes"
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
)

var pool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

func get() *bytes.Buffer {
	b := pool.Get().(*bytes.Buffer)
	b.Reset()
	return b
}

func release(b *bytes.Buffer) { pool.Put(b) }

func work(s string) {
	b := get()
	b.WriteString(s)
	if b.Len() < 8 {
		release(b)
	}
	release(b) // maybe double_put
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	work("short")
	x := get()
	y := get()
	x.WriteString("alice")
	y.WriteString("bob")
	fmt.Println(x.String(), y.String())
}

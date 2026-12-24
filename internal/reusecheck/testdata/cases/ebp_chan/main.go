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
func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	ch := make(chan []byte, 1)
	b := get()
	b.WriteString("alice")
	ch <- b.Bytes() // maybe escaped_before_put
	pool.Put(b)
	get().WriteString("bob")
	fmt.Println(string(<-ch))
}

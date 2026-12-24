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
	b := get()
	b.WriteString("alice")
	s := b.String()
	pool.Put(b)
	c := get()
	c.WriteString("bob")
	fmt.Println(s)
	fmt.Println(c.String())
}

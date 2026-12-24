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

func work() {
	b := get()
	defer pool.Put(b)
	b.WriteString("work")
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	work()
	x := get()
	y := get()
	x.WriteString("alice")
	y.WriteString("bob")
	fmt.Println(x.String(), y.String())
}

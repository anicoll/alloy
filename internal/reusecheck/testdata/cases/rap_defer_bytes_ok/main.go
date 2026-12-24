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

func render(s string) []byte {
	b := get()
	defer pool.Put(b)
	b.WriteString(s)
	return bytes.Clone(b.Bytes())
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	x := render("alice")
	y := render("bob")
	fmt.Println(string(x), string(y))
}

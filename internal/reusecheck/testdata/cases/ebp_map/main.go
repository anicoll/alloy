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

var cache = map[string][]byte{}

func store(k string) {
	b := get()
	b.WriteString("value-" + k)
	cache[k] = b.Bytes() // want escaped_before_put
	pool.Put(b)
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	store("alice")
	store("bob")
	fmt.Println(string(cache["alice"]))
}

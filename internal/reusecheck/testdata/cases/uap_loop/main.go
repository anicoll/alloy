package main

import (
	"bytes"
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
)

type worker struct{ pool sync.Pool }

func (w *worker) get() *bytes.Buffer {
	if b, ok := w.pool.Get().(*bytes.Buffer); ok {
		b.Reset()
		return b
	}
	return new(bytes.Buffer)
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	w := &worker{}
	b := w.get()
	var other *bytes.Buffer
	for i, name := range []string{"alice", "bob"} {
		b.WriteString(name) // maybe use_after_put
		if i == 0 {
			w.pool.Put(b) // maybe double_put
			other = w.get()
			other.WriteString("other:")
		}
	}
	fmt.Println(other.String())
}

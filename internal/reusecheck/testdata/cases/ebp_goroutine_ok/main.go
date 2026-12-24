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
	var wg sync.WaitGroup
	start := make(chan struct{})
	p := get()
	*p = append(*p, "alice"...)
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		fmt.Println(string(*p))
	}()
	close(start)
	wg.Wait()
	pool.Put(p)
	q := get()
	*q = append(*q, "bob"...)
}

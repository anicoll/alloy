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

type server struct{ last []byte }

func (s *server) handle(req string) {
	p := get()
	defer pool.Put(p)
	*p = append(*p, req...)
	s.last = *p // maybe escaped_before_put
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	a, b := &server{}, &server{}
	a.handle("alice")
	b.handle("bob")
	fmt.Println(string(a.last))
}

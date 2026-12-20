package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
)

var _ = strings.ToUpper
var _ sync.Mutex
var sum int
var peak uint64

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}
func measure() {
	if h := heapMiB(); h > peak {
		peak = h
	}
}
func use(buf []byte) {
	for j := 0; j < len(buf); j += 4096 {
		buf[j] = byte(j)
	}
	sum += int(buf[4096])
}
var f func(int)
type T struct{ d int }
func (t T) String() string { if t.d > 0 { f(t.d - 1) }; return "t" }
type A = T
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if i == 0 { _ = fmt.Sprint(A{depth}) }
		if depth == 0 && i == 1 { measure() }
	}
}

func main() {
	f = func(d int) { walk(d) }
	walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}

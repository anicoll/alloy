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
func again(d int) bool { if d > 0 && sum >= 0 { f(d - 1) }; return false }
func walk(depth int) {
	for i := 0; i < 2 && !again(depth*boolInt(i == 0)); i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth == 0 && i == 1 { measure() }
	}
}
func boolInt(b bool) int { if b { return 1 }; return 0 }

func main() {
	f = func(d int) { walk(d) }
	walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}

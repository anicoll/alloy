package main

import (
	"sort"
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
var done = map[int]bool{}
func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		xs := []int{3, 1, 2}
		sort.Slice(xs, func(a, b int) bool { if depth > 0 && i == 0 && !done[depth] { done[depth] = true; f(depth - 1) }; return xs[a] < xs[b] })
		if depth == 0 && i == 1 { measure() }
	}
}

func main() {
	f = func(d int) { walk(d) }
	walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}

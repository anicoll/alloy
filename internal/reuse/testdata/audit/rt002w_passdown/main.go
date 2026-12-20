package main

import (
	"fmt"
	"runtime"
)

var peak uint64
var sum int

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

//go:noinline
func first(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	return int(b[0])
}

// The callee reads the buffer it is given only before recursing, so the stock
// program keeps no buffer alive down the recursion; a rewrite that retains
// each frame's buffer would keep one per frame.
func walk(prev []byte, d int) {
	sum += first(prev)
	for i := 0; i < 1; i++ {
		buf := make([]byte, 1<<20)
		for j := 0; j < len(buf); j += 4096 {
			buf[j] = byte(j)
		}
		if d > 0 {
			walk(buf, d-1)
		} else if h := heapMiB(); h > peak {
			peak = h
		}
	}
}

func main() {
	walk(nil, 50)
	fmt.Println("retained buffers at the leaf:", peak/10, sum)
}

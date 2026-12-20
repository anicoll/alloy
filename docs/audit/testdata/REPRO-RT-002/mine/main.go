package main

import (
	"fmt"
	"runtime"
)

var peak uint64

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

func visit(depth int) int {
	n := 0
	for i := 0; i < 1; i++ {
		scratch := make([]byte, 512<<10) // dead before the recursive call
		scratch[0] = byte(i)
		n += int(scratch[0])
		if depth > 0 {
			n += visit(depth - 1)
		} else if h := heapMiB(); h > peak {
			peak = h
		}
	}
	return n
}

func main() {
	visit(60)
	fmt.Println("peak heap MiB at leaf:", peak)
}

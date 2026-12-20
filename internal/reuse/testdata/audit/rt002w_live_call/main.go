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

// The recursive call happens while buf is still needed afterwards, so the
// stock program keeps one buffer per frame alive as well: retention is equal.
// The rewrite would be safe, but that is not provable without a precise
// liveness analysis, so it is declined (a simple last-use scan was unsound).
func walk(d int) {
	for i := 0; i < 1; i++ {
		buf := make([]byte, 1<<20)
		for j := 0; j < len(buf); j += 4096 {
			buf[j] = byte(j)
		}
		if d > 0 {
			walk(d - 1)
		} else if h := heapMiB(); h > peak {
			peak = h
		}
		for j := 0; j < len(buf); j += 4096 {
			sum += int(buf[j])
		}
	}
}

func main() {
	walk(30)
	fmt.Println("all frames live:", peak >= 30 && peak < 36, sum)
}

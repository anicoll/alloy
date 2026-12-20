package main

import (
	"fmt"
	"runtime"
)

var sum int
var peak uint64

func heapMiB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

type T struct{ f func(int) }

func (t *T) walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		for j := 0; j < len(buf); j += 4096 {
			buf[j] = byte(j)
		}
		sum += int(buf[4096])
		if depth > 0 && i == 0 {
			t.f(depth - 1)
		}
		if depth == 0 && i == 1 {
			if h := heapMiB(); h > peak {
				peak = h
			}
		}
	}
}

func main() {
	t := &T{}
	t.f = t.walk
	t.walk(100)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}

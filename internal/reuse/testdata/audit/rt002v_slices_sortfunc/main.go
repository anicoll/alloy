package main

import (
	"fmt"
	"runtime"
	"slices"
)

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

var cmp func(a, b int) int
var dd int

func walk(depth int) {
	for i := 0; i < 2; i++ {
		buf := make([]byte, 1<<20)
		use(buf)
		if depth > 0 && i == 0 {
			s := []int{2, 1}
			slices.SortFunc(s, cmp)
		}
		if depth == 0 && i == 1 {
			measure()
		}
	}

}

func main() {
	cmp = func(a, b int) int {
		dd++
		if dd < 100 {
			walk(1)
		} else if dd == 100 {
			measure()
		}
		return a - b
	}
	walk(1)
	fmt.Println("heap MiB at deepest point:", peak, sum)
}

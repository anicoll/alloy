package main

/*
static int twice(int x) { return 2 * x; }
*/
import "C"

import (
	"fmt"
	"runtime"
)

var sink int

func f(msgs []string) int {
	t := 0
	for _, m := range msgs {
		buf := make([]byte, 1<<16)
		copy(buf, m)
		for _, c := range buf[:len(m)] {
			t += int(c)
		}
		sink += len(buf)
	}
	return t
}

func main() {
	msgs := make([]string, 1000)
	for i := range msgs {
		msgs[i] = "abc"
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	r := f(msgs)
	runtime.ReadMemStats(&b)
	fmt.Println(r, C.twice(2), "mallocs:", b.Mallocs-a.Mallocs)
}

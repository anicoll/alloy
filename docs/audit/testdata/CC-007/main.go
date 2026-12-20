package main

import (
	"fmt"
	"time"
)

var x int // plain variable: written by the child, read by main with no synchronization

func main() {
	data := make([]byte, 64)
	go func() {
		x = 1
		_ = data[0] // an instrumented access: calls into the tracker (global mutex)
	}()
	time.Sleep(50 * time.Millisecond)
	_ = data[1] // instrumented access: takes the same tracker mutex
	fmt.Println("x =", x) // racy read of x
}

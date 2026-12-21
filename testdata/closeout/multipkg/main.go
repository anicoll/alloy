package main

import (
	"fmt"

	"multipkg/sub"
)

var sink int

func consume(b []byte) { sink += len(b) + int(b[0]) }

func work(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 100000)
		buf[0] = byte(i)
		consume(buf)
	}
}

func main() { work(3); sub.Work(3); fmt.Println(sink, sub.Sink) }

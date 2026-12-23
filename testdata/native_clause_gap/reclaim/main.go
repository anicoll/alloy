package main

import "fmt"

var sink int

func consume(b []byte) {
	for _, c := range b {
		sink += int(c)
	}
}

// Every iteration's buffer is confined to that iteration.
func process(messages [][]byte) {
	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)
		consume(buffer)
	}
}

// The clause is not observed, because the function uses goto.
func count() {
again:
	switch {
	default:
		sink++
	}
	if sink < 0 {
		goto again
	}
}

func main() {
	process([][]byte{[]byte("hello"), []byte("world!!"), []byte("x")})
	count()
	fmt.Println(sink)
}

package main

import "fmt"

var sink int

func consume(b []byte) {
	for _, c := range b {
		sink += int(c)
	}
}

// The previous iteration's buffer survives the back edge, so reusing one
// buffer would corrupt it: the analyser must decline this loop.
func process(messages [][]byte) {
	var previous []byte

	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)

		consume(previous)

		previous = buffer
		sink++
	}
}

func main() {
	process([][]byte{[]byte("hello"), []byte("world!!"), []byte("x")})
	fmt.Println(sink)
}

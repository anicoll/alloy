package main

import "fmt"

var sink int

func consume(b []byte) {
	for _, c := range b {
		sink += int(c)
	}
}

func process(messages [][]byte) {
	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)
		consume(buffer)
	}
}

func main() {
	process([][]byte{[]byte("hello"), []byte("world!!"), []byte("x")})
	fmt.Println(sink)
}

package main

import "fmt"

var sink int

func consume(b []byte) {
	for _, c := range b {
		sink += int(c)
	}
}

// Three scratch buffers share each iteration: an eligible region cohort.
func process(messages [][]byte) {
	for _, message := range messages {
		a := make([]byte, len(message))
		b := make([]byte, len(message)+1)
		c := make([]byte, 3)

		copy(a, message)
		copy(b, message)
		copy(c, message)
		consume(a)
		consume(b)
		consume(c)
		sink++
	}
}

func main() {
	process([][]byte{[]byte("hello"), []byte("world!!"), []byte("xyz"), []byte("abcd"), []byte("q")})
	fmt.Println(sink)
}

package main

import "fmt"

var sink int

func write(b []byte) error {
	for _, c := range b {
		sink += int(c)
	}
	return nil
}

// The loop body ends in an if statement, so there is no simple final
// statement to release after: the release goes at the end of the body.
func process(messages [][]byte) {
	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)
		if err := write(buffer); err != nil {
			panic(err)
		}
	}
}

func main() {
	process([][]byte{[]byte("hello"), []byte("world!!"), []byte("x")})
	fmt.Println(sink)
}

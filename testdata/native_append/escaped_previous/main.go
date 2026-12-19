package main

import "fmt"

var published []byte

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// The old storage is published before it is grown: it outlives the append.
func main() {
	s := make([]byte, 4)
	published = s
	s = append(s, 1)
	fmt.Println(sum(s) + sum(published))
}

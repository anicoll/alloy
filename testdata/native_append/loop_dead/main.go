package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// The accumulator is consumed by a non-retaining call, so each replaced
// generation is dead the moment the append returns.
func main() {
	var acc []byte
	for i := 0; i < 20; i++ {
		acc = append(acc, byte(i))
	}
	fmt.Println(sum(acc))
}

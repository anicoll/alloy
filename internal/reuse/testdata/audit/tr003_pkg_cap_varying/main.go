package main

import "fmt"

// package-level function shadows the builtin cap for this package
func cap(b []byte) int { return 1 << 20 } // every buffer "has" enough capacity

func f(rounds int) int {
	total := 0
	for r := 0; r < rounds; r++ {
		buf := make([]byte, 5+r)
		buf[0] = byte(r)
		buf[4+r] = byte(r)
		total += int(buf[0]) + int(buf[4+r])
	}
	return total
}

func main() { fmt.Println(f(4)) }

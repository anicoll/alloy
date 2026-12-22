// cf_nested_safe: the allocation is in the inner of two loops.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(rows, cols int) int {
	total := 0
	for r := 0; r < rows; r++ {
		for i := 0; i < cols; i++ {
			n := 4 + i%2
			b := make([]byte, n)
			fill(b, byte('a'+3*r+i))
			if i == 1 {
				continue
			}
			total += tally(b)
		}
	}
	return total
}

func main() { fmt.Println(run(3, 3)) }

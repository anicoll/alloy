package main

import "fmt"

// A correct program whose clauses reuse names, and leave through a label.
func main() {
	total := 0
loop:
	for i := 0; ; i++ {
		switch b := i; b {
		case 0:
			b := make([]int, 2)
			b[0] = i
			total += b[0]
		case 1:
			b := 7
			total += b
		default:
			break loop
		}
	}
	fmt.Println(total)
}

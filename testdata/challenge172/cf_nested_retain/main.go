// cf_nested_retain: a labelled structure keeps the first buffer of each row
// until the row ends.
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
		var head []byte
		for i := 0; i < cols; i++ {
			n := 4 + i%2
			b := make([]byte, n)
			fill(b, byte('a'+3*r+i))
			if i == 0 {
				head = b
			}
			total += tally(b)
		}
		total = total*3 + tally(head)
	}
	return total
}

func main() { fmt.Println(run(3, 3)) }

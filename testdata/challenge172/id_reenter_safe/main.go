// id_reenter_safe: the function calls itself while its buffer is live and
// reads the buffer afterwards.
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

func run(depth int, sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i+7*depth))
		if depth > 0 {
			total += run(depth-1, sizes)
		}
		total = total*3%1000003 + tally(b)
	}
	return total
}

func main() { fmt.Println(run(2, []int{5, 7, 5})) }

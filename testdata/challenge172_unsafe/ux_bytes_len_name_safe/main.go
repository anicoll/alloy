// ux_bytes_len_name_safe: the length uses variables that have the names
// Alloy gives to its own.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		alloyReuseN, alloyReuseB := n, n/5
		b := make([]byte, alloyReuseN+alloyReuseB)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{30, 20, 25, 30}))
}

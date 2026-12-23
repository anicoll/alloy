// gx_region_plain_safe: two plain buffers per iteration, no generics anywhere.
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
		a := make([]byte, n)
		c := make([]byte, n+2)
		total += 1000 * (tally(a) + tally(c))
		fill(a, byte('a'+i))
		fill(c, byte('n'+i))
		total = total*3 + tally(a) - tally(c)
	}
	return total
}

func main() {
	fmt.Println(run([]int{6, 4, 7, 5}))
}

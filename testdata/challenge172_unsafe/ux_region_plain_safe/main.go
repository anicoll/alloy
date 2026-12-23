// ux_region_plain_safe: control: the simplest documented shape.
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
		b := make([]byte, n+2)
		total = total*7 + len(a) + 3*len(b) + 1000*(tally(a)+tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += (tally(a) - tally(b)) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}

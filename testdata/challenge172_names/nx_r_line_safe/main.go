// nx_r_line_safe: both buffers claim one position and neither is kept.
package main

import "fmt"

func run(sizes []int) (t int) {
	for i, n := range sizes {
		a := /*line r.y:3:3*/ make([]byte, n)
		b := /*line r.y:3:3*/ make([]byte, n)
		t = t*3 + tally(a) + tally(b)
		fill(a, byte(i+1))
		copy(b, a[1:])
		t = t*2 + tally(a) - tally(b)
	}
	return t
}

func main() { fmt.Println(run([]int{3, 3, 2})) }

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

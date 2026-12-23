// nx_r_names_safe: inner blocks reuse the names a and b for reslices; nothing leaves the iteration.
package main

import "fmt"

func run(sizes []int) (t int) {
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		t = t*3 + tally(a) + tally(b)
		{
			a, b := b[:n], a[:1]
			fill(a, byte(i+1))
			b[0] = 9
		}
		t = t*2 + tally(a) + tally(b)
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

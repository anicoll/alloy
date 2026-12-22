// nx_line_block_funcs: a block line directive gives two functions one position; only keepAll retains.
package main

import "fmt"

func total(sizes []int) (t int) {
	for i, n := range sizes {
		buf := /*line gen.x:7:3*/ make([]byte, n)
		fill(buf, byte(i+1))
		t += tally(buf)
	}
	return t
}

func keepAll(sizes []int) (out [][]byte) {
	for i, n := range sizes {
		buf := /*line gen.x:7:3*/ make([]byte, n)
		fill(buf, byte(i+1))
		out = append(out, buf)
	}
	return out
}

func main() {
	fmt.Println(total([]int{3, 3, 2}))
	fmt.Println(keepAll([]int{3, 3, 2}))
}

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

// yx_n_slicekept_safe: a copy of a part of the buffer of round 1 is read after the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(sizes []int) int {
	total := 0
	var held []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		if i == 1 {
			held = append([]byte{}, b[1:3]...)
		}
		total += sum(b)
	}
	return total*1000 + sum(held)
}

func main() { fmt.Println(run([]int{5, 6, 3, 4})) }

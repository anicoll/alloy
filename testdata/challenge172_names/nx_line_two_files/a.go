// nx_line_two_files: two files both claim to be shared.y:12:1; the one in b.go keeps its buffers.
package main

import "fmt"

func total(sizes []int) (t int) {
	for i, n := range sizes {
//line shared.y:12:1
		buf := make([]byte, n)
		fill(buf, byte(i+1))
		t += tally(buf)
	}
	return t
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

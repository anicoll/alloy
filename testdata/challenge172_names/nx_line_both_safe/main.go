// nx_line_both_safe: two loops claim one position and neither keeps its buffer.
package main

import "fmt"

func run(sizes []int) (t int) {
	for i, n := range sizes {
//line same.go:30:1
		buf := make([]byte, n)
		t = t*3 + tally(buf)
		fill(buf, byte(i+1))
	}
	for i, n := range sizes {
//line same.go:30:1
		buf := make([]byte, n)
		t = t*5 + tally(buf)
		fill(buf, byte(i+2))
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

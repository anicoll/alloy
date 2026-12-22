// calls_mapkey_safe: a byte value of the buffer is a map key.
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

var index = map[byte]int{}

func note(b []byte, i int) { index[b[len(b)/2]] = i }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		note(b, i)
		total += tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	fmt.Println(len(index))
}

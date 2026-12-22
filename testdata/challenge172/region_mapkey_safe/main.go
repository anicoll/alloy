// region_mapkey_safe: a byte value of one member is a map key.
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

func note(b []byte, i int) { index[b[0]] = i }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		note(b, i)
		total += tally(a) + tally(b)
	}
	fmt.Println(len(index))
	return total
}

func main() {
	fmt.Println(run([]int{6, 6, 6, 6}))
}

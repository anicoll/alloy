// region_ring_safe: as region_ring_retain, but the ring holds copies.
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
	var older, old []byte
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total = total*3 + tally(older)
		older, old = old, append([]byte(nil), b[1:3]...)
		total += tally(a)
	}
	return total
}

func main() {
	fmt.Println(run([]int{6, 6, 6, 6}))
}

// cx_region_genput_retain: generic helpers choose the cell and store into it.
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

var kept []byte

func choose[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}

func put[T []byte](d *T, v T) int {
	*d = v
	return tally(*d)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		var tmp []byte
		total += put(choose(i == 0, &kept, &tmp), b)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

// cx_bytes_retptr_safe: as the retain twin, but every possible destination is a local
// that dies in the same round.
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

var empty []byte

// held is the address of a cell, not a buffer.
var held = &empty

// pick returns the address of the local that holds v.
func pick(v []byte, i int) *[]byte {
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		d := pick(b, i)
		if i == 0 {
			total += len(*d)
		}
		total += tally(*d)
	}
	return total*100000 + tally(*held)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

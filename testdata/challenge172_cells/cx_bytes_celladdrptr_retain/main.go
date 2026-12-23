// cx_bytes_celladdrptr_retain: the address of the cell is stored through a pointer that
// refers to a local or to the package variable held.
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

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	var loc *[]byte
	at := &loc
	if i == 0 {
		at = &held
	}
	*at = d
	total += tally(*d)
	return total
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		total += stash(b, i)
	}
	return total*100000 + tally(*held)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

// cx_region_celladdrptr_retain: the address of the cell is stored through a pointer that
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
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		total += stash(b, i)
	}
	return total*100000 + tally(*held)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

// cx_bytes_linked_retain: a local cell is linked to itself, or in round 0 to a
// package-level cell, and the store follows the link.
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

type cell struct {
	v    []byte
	next *cell
}

var root cell

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	var l cell
	l.next = &l
	if i == 0 {
		l.next = &root
	}
	l.next.v = v
	total += tally(l.next.v)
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
	return total*100000 + tally(root.v)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

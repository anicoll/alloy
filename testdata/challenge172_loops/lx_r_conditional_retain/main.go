// lx_r_conditional_retain: the second buffer exists only in some rounds and is
// kept whenever it does.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func main() {
	var notes [][]byte
	t := 0
	for i, n := range []int{4, 5, 6, 4} {
		a := make([]byte, n)
		fill(a, byte(i))
		t += sum(a)
		if i != 1 {
			note := make([]byte, 3)
			fill(note, byte('a'+4*i))
			notes = append(notes, note)
		}
	}
	fmt.Printf("%d %s\n", t, notes)
}

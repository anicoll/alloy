// One member of the cohort is stored through a pointer to a local variable or to
// an element of a package variable.
package main

import "fmt"

var tab [2][]byte

func keep(b []byte, i int) int {
	cur := b
	dst := &cur
	if i >= 0 {
		dst = &tab[i%2]
	}
	*dst = cur
	return len(cur)
}

func main() {
	n := 0
	for i := range 5 {
		x := make([]byte, 4)
		y := make([]byte, 4)
		x[0] = byte('a' + i)
		copy(y, x)
		if i > 1 {
			fmt.Printf("%c%c ", tab[0][0], tab[1][0])
		}
		keep(y, i)
		n += int(x[0])
	}
	fmt.Println(n)
}

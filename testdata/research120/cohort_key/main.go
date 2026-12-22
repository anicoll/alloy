// Command cohort_key: two sibling buffers, one kept as a pointer map key (OWN-004,
// -regions).
package main

import "fmt"

var m = map[*byte]int{}

func remember(a []byte) { m[&a[0]] = 1 }

func cohort(rounds int) {
	for r := 0; r < rounds; r++ {
		n := 16 + r - r
		a := make([]byte, n)
		b := make([]byte, n+3)
		a[0] = 1
		b[0] = 1
		remember(a)
	}
}

func main() { cohort(3); fmt.Println(len(m)) }

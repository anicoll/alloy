// cx_region_swapval_retain: the value first rests in a local, then a callee swaps the
// contents of the two cells.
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

func exchange(p, q *[]byte) {
	*p, *q = *q, *p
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
		tmp := b
		if i == 0 {
			exchange(&tmp, &kept)
		}
		total += tally(tmp)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

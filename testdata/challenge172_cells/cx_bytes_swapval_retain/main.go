// cx_bytes_swapval_retain: the value first rests in a local, then a callee swaps the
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

func exchange(p, q *[]byte) {
	*p, *q = *q, *p
}

// stash stores v and reports its contents.
func stash(v []byte, i int, far *[]byte) int {
	total := 0
	tmp := v
	if i == 0 {
		exchange(&tmp, far)
	}
	total += tally(tmp)
	return total
}

func run(sizes []int) int {
	total := 0
	kept := new([]byte)
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		total += stash(b, i, kept)
	}
	return total*100000 + tally(*kept)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

// cx_bytes_ptrptr_safe: as the retain twin, but every possible destination is a local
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

var reg struct {
	hits int
	v    []byte
}

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	var tmp, spare []byte
	near, far := &tmp, &spare
	pp := &near
	if i == 0 {
		pp = &far
	}
	**pp = v
	total += tally(**pp)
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
	return total*100000 + tally(reg.v)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

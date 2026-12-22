// cx_bytes_lap_safe: as the retain twin, but every possible destination is a local that
// dies in the same round.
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

var shelf [3][]byte

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	tmp := v
	var none, spare []byte
	d := &none
	for j := 0; j < 2; j++ {
		if i == 0 {
			to := &spare
			*to = *d
		}
		total += tally(*d)
		d = &tmp
	}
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
	return total*100000 + tally(shelf[1])
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

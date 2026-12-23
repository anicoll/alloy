// cx_bytes_twolevel_safe: as the retain twin, but every possible destination is a local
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

var kept []byte

func save(p *[]byte) { store(p) }

func store(p *[]byte) { kept = *p }

func size(p *[]byte) int { return len(*p) }

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	if i == 0 {
		total += size(d)
	}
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
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

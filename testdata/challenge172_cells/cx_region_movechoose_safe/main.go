// cx_region_movechoose_safe: as the retain twin, but every possible destination is a
// local that dies in the same round.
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

func move(to, from *[]byte) { *to = *from }

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	tmp := v
	var none, spare []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	to := &none
	if i == 0 {
		to = &spare
	}
	move(to, d)
	total += tally(tmp)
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
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

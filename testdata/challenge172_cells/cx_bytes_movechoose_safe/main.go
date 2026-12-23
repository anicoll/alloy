// cx_bytes_movechoose_safe: as the retain twin, but every possible destination is a local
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

func move(to, from *[]byte) { *to = *from }

// stash stores v and reports its contents.
func stash(v []byte, i int, far *[]byte) int {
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

func run(sizes []int, out *[]byte) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		total += stash(b, i, out)
	}
	return total
}

func main() {
	var kept []byte
	fmt.Println(run([]int{40, 33, 40, 40}, &kept))
	fmt.Println(tally(kept))
}

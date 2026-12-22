// cx_region_readback_retain: the value is read back through a pointer to one of two
// locals and that result is stored in the long-lived cell.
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

// stash stores v and reports its contents.
func stash(v []byte, i int, far *[]byte) int {
	total := 0
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	if i == 0 {
		to := far
		*to = *d
	}
	total += tally(*d)
	return total
}

func run(sizes []int) int {
	total := 0
	kept := new([]byte)
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		total += stash(b, i, kept)
	}
	return total*100000 + tally(*kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

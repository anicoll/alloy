// cx_bytes_pickmethod_retain: a method returns the address of its local, on one path by
// way of a helper.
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

type desk struct{ limit int }

// pick returns the address of the local that holds v.
func (k desk) pick(v []byte, i int) *[]byte {
	tmp, none := v, []byte(nil)
	if i < k.limit {
		return sel(&tmp, &none, true)
	}
	d := &none
	if i > 9 {
		d = &tmp
	}
	return d
}

func sel(a, b *[]byte, first bool) *[]byte {
	if first {
		return a
	}
	return b
}

func run(sizes []int) int {
	total := 0
	var got []byte
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		if i == 0 {
			got = *(desk{3}).pick(b, i)
		}
		total += tally(got)
	}
	return total*100000 + tally(got)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

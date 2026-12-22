// cx_region_pickgen_retain: a generic callee returns the address of its local.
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

// pick returns the address of the local that holds v.
func pick[T any](v T, i int) *T {
	tmp := v
	var none T
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func run(sizes []int) int {
	total := 0
	var got []byte
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		if i == 0 {
			got = *pick(b, i)
		}
		total += tally(got)
	}
	return total*100000 + tally(got)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

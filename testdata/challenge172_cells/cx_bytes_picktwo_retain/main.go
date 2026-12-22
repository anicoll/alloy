// cx_bytes_picktwo_retain: the address of the cell is passed up through two returns
// before the load.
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
func pick(v []byte, i int) *[]byte {
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func pick2(v []byte, i int) *[]byte { return pick(v, i) }

func run(sizes []int) int {
	total := 0
	var got []byte
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		if i == 0 {
			got = *pick2(b, i)
		}
		total += tally(got)
	}
	return total*100000 + tally(got)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

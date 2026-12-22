// cx_bytes_pickround_retain: the pointer that a callee returned in round 0 is loaded in
// round 1, when that buffer must still be intact.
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

func run(sizes []int) int {
	total := 0
	prev := new([]byte)
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		d := pick(b, i)
		if i == 1 {
			total += tally(*prev)
		}
		prev = d
		total += tally(*d)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

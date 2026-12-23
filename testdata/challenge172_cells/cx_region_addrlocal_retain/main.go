// cx_region_addrlocal_retain: the harmless side is an element of a local array.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		var loc [2][]byte
		d := &loc[1]
		if i == 0 {
			d = &shelf[1]
		}
		*d = b
		total += tally(*d)
	}
	return total*100000 + tally(shelf[1])
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

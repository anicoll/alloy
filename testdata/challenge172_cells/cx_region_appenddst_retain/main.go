// cx_region_appenddst_retain: append writes the header in place into an array that may be
// local or long-lived.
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

var shelf [1][]byte

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		var loc [1][]byte
		d := loc[:0]
		if i == 0 {
			d = shelf[:0]
		}
		d = append(d, b)
		total += tally(d[0])
	}
	return total*100000 + tally(shelf[0])
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}

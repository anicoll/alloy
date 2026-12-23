// cx_bytes_rangefunc_retain: a range over a function leaves d on the long-lived cell in round 0.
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

func cells(a, b *[]byte) func(yield func(*[]byte) bool) {
	return func(yield func(*[]byte) bool) {
		if yield(a) {
			yield(b)
		}
	}
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var tmp []byte
		var d *[]byte
		for c := range cells(&kept, &tmp) {
			d = c
			if i == 0 {
				break
			}
		}
		*d = b
		total += tally(*d)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

// cx_bytes_copydst_retain: copy writes the header into a slice that may be local or long-lived.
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
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var loc [1][]byte
		d := loc[:]
		if i == 0 {
			d = shelf[:]
		}
		copy(d, [][]byte{b})
		total += tally(d[0])
	}
	return total*100000 + tally(shelf[0])
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

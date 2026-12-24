// yx_b_secondresult_retain: from returns a part of its argument; the result of the second call outlives the round.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func from(b []byte, at int) []byte { return b[at:] }

func run(sizes []int) (int, [][]byte) {
	total := 0
	var ends [][]byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		x := from(b, 0)
		y := from(b, 2)
		total += len(x) + int(y[0])
		ends = append(ends, y)
	}
	return total, ends
}

func main() {
	total, ends := run([]int{5, 3, 6, 4})
	fmt.Println(total)
	for _, e := range ends {
		fmt.Println(string(e))
	}
}

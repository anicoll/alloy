// yx_b_secondresult_safe: the results of both calls are only read in the round.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func from(b []byte, at int) []byte { return b[at:] }

func run(sizes []int) (int, []string) {
	total := 0
	var ends []string
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		x := from(b, 0)
		y := from(b, 2)
		total += len(x) + int(y[0])
		ends = append(ends, string(y))
	}
	return total, ends
}

func main() {
	total, ends := run([]int{5, 3, 6, 4})
	fmt.Println(total)
	for _, e := range ends {
		fmt.Println(e)
	}
}

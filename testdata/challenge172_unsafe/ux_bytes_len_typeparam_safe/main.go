// ux_bytes_len_typeparam_safe: the length has a type parameter type; for
// int8, 100+100 is -56 and must panic, for uint16 it is 200.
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

type count interface{ ~int8 | ~uint16 }

func run[N count](sizes []N) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n+n)
		total = total*7 + len(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
		fmt.Println(total)
	}
	return total
}

func main() {
	fmt.Println(run([]uint16{100, 20, 100}))
	fmt.Println(run([]int8{60, 20, 100}))
}

// yx_r_resultofpair_retain: longer is called with both members and then with one of them, and that result outlives the round.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func longer(x, y []byte) []byte {
	if len(x) > len(y) {
		return x
	}
	return y
}

func run(sizes []int) (int, []byte) {
	total := 0
	var top []byte
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, 4)
		fill(a, byte('a'+4*i))
		fill(b, byte('A'+4*i))
		total += int(longer(a, b)[0])
		top = longer(a, top)
	}
	return total, top
}

func main() {
	total, top := run([]int{5, 3, 6, 4})
	fmt.Println(total, string(top))
}

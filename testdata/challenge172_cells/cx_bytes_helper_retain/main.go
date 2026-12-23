// cx_bytes_helper_retain: an early return in a helper picks which of its two arguments
// the store goes to.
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

func where(near, far *[]byte, i int) *[]byte {
	if i > 0 {
		return near
	}
	return far
}

func run(sizes []int, out *[]byte) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var tmp []byte
		d := where(&tmp, out, i)
		*d = b
		total += tally(*d)
	}
	return total
}

func main() {
	var kept []byte
	fmt.Println(run([]int{40, 33, 40, 40}, &kept))
	fmt.Println(tally(kept))
}

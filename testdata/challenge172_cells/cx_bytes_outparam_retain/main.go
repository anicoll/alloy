// cx_bytes_outparam_retain: a callee redirects the destination through an out parameter.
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

func aim(out **[]byte, to *[]byte, on bool) {
	if on {
		*out = to
	}
}

func run(sizes []int) int {
	total := 0
	var kept []byte
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var tmp []byte
		d := &tmp
		aim(&d, &kept, i == 0)
		*d = b
		total += tally(*d)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

// ux_bytes_len_capedge_safe: lengths of 1 MiB - 1, 1 MiB and 1 MiB + 1
// built from a float constant; contents, length and capacity do not depend
// on which are kept.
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

const mib = 1024.0 * 1024

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, mib+n-2)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{2, 1, 3, 2, 1}))
}

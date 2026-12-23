// cx_bytes_deferread_retain: only a function deferred before the loop reads the cell,
// after the last round.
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

func run(sizes []int) int {
	total := 0
	var kept []byte
	defer func() { fmt.Println("kept", tally(kept)) }()
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var tmp []byte
		d := &tmp
		if i == 0 {
			d = &kept
		}
		*d = b
		total += tally(*d)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

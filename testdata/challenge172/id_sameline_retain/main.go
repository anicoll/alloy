// id_sameline_retain: two allocations on one line, the second is kept.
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

// The two allocations are deliberately on one line (gofmt would split them).
func run(sizes []int) int {
	total := 0
	var kept []byte
	for i, n := range sizes {
		a := make([]byte, n); b := make([]byte, n+1)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total = total*3 + tally(a)
		if i == 0 {
			kept = b
		}
	}
	return total + 100000*tally(kept)
}

func main() { fmt.Println(run([]int{40, 33, 48, 40})) }

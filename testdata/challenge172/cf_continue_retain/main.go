// cf_continue_retain: the buffer is saved just before a continue.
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
	var skipped []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i%2 == 1 {
			if skipped == nil {
				skipped = b
			}
			continue
		}
		total += tally(b)
	}
	return total + 100000*tally(skipped)
}

func main() {
	fmt.Println(run([]int{40, 33, 38, 40}))
}

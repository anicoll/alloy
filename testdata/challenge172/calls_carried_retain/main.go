// calls_carried_retain: the previous buffer is read after the next one is
// allocated and filled.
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
	var prev []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total = total*3 + tally(prev)
		prev = b
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}

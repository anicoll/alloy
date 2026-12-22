// calls_carried_masked_retain: calls_carried_retain plus an unrelated select
// that a checker may not support.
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
	tick := make(chan int, 1)
	select {
	case tick <- 1:
	default:
	}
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

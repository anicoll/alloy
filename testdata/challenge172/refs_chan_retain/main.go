// refs_chan_retain: a buffered channel holds the first buffer.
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
	q := make(chan []byte, 1)
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			q <- b
		}
	}
	return total + tally(<-q)
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}

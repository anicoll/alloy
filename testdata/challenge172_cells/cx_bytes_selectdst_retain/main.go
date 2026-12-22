// cx_bytes_selectdst_retain: a select receives the destination from one of two channels;
// exactly one is ready.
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

var kept []byte

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var tmp []byte
		near, far := make(chan *[]byte, 1), make(chan *[]byte, 1)
		if i == 0 {
			far <- &kept
		} else {
			near <- &tmp
		}
		var d *[]byte
		select {
		case d = <-near:
		case d = <-far:
		}
		*d = b
		total += tally(*d)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

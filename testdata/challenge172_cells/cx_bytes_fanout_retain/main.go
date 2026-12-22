// cx_bytes_fanout_retain: one store statement in a loop writes both cells, each when it is empty.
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

var shelf [3][]byte

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	var tmp []byte
	for _, d := range [...]*[]byte{&tmp, &shelf[1]} {
		if *d == nil {
			*d = v
		}
	}
	total += tally(tmp)
	return total
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		total += stash(b, i)
	}
	return total*100000 + tally(shelf[1])
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

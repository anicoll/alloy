// cx_bytes_mapdst_retain: the map that receives the value may be a local or the package one.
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

var book = map[int][]byte{}

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	near := map[int][]byte{}
	d := near
	if i == 0 {
		d = book
	}
	d[0] = v
	total += tally(d[0])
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
	return total*100000 + tally(book[0])
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}

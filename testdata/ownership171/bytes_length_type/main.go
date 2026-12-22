// Command bytes_length_type has lengths whose value or type depends on being an
// argument of make: a constant there is an int, whatever its default type is.
package main

import "fmt"

const sep = ','

type size uint32

func sum(b []byte) int {
	s := 0
	for i := range b {
		s += int(b[i])
		b[i] = 0xff
	}
	return s
}

func run(j, k uint, n size) {
	for range 2 {
		a := make([]byte, 'a'<<k>>k)
		b := make([]byte, 1.0<<j)
		c := make([]byte, (sep<<k)>>k)
		d := make([]byte, 1e3)
		e := make([]byte, n<<k>>k)
		f := make([]byte, min(n, 9.0))
		fmt.Println(sum(a), len(a), cap(a), sum(b), len(b), sum(c), len(c), sum(d), len(d), sum(e), len(e), sum(f), len(f))
	}
}

func main() {
	run(1, 1, 5)
	run(2, 40, 5)
}

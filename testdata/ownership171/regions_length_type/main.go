// Command regions_length_type is bytes_length_type for a cohort.
package main

import "fmt"

const sep = ','

func sum(b []byte) int {
	s := 0
	for i := range b {
		s += int(b[i])
		b[i] = 0xff
	}
	return s
}

func run(k uint) {
	for range 2 {
		a := make([]byte, sep<<k>>k)
		b := make([]byte, sep<<(k+1)>>k)
		fmt.Println(sum(a), len(a), cap(a), len(b), sum(b))
	}
}

func main() {
	run(1)
	run(40)
}

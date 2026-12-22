// lx_t_identity_retain: a pointer to the previous record is compared with the
// new one, and both are live.
package main

import "fmt"

type rec struct {
	next *rec
	n    int
}

func main() {
	var prev *rec
	same, t := 0, 0
	for i := range 4 {
		r := &rec{n: i + 1}
		if r == prev {
			same++
		}
		if prev != nil {
			t = t*10 + prev.n
		}
		prev = r
	}
	fmt.Println(same, t)
}

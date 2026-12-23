// lx_t_pointerarray_retain: an array of pointers keeps the last three records.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

func main() {
	var last [3]*rec
	t := 0
	for i := range 6 {
		r := &rec{name: "r", n: i + 1}
		last[i%len(last)] = r
		for _, p := range last {
			if p != nil {
				t += p.n
			}
		}
	}
	fmt.Println(t, last[0].n, last[1].n, last[2].n)
}

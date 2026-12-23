// lx_t_recoverrerun_safe: a nil dereference abandons the loop, and the second
// call sees only nil fields again.
package main

import "fmt"

type rec struct {
	next *rec
	n    int
}

func run(sizes []int, bad int) (t int) {
	defer func() {
		if recover() != nil {
			t += 1000
		}
	}()
	for i, n := range sizes {
		rs := make([]rec, n)
		for j := range rs {
			if rs[j].next != nil {
				t += 100000
			}
			rs[j].n = j
			if i != bad {
				rs[j].next = &rs[0]
			}
		}
		t += rs[n-1].next.n + rs[n-1].n
	}
	return t
}

func main() { fmt.Println(run([]int{3, 4, 5}, 1), run([]int{3, 4, 5}, 9)) }

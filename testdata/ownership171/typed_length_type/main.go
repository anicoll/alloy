// Command typed_length_type has lengths of type int in make only, and of a type
// defined as int.
package main

import "fmt"

type rec struct{ name *string }

type size int

var shared = "x"

func count(rs []rec) int {
	n := 0
	for i := range rs {
		if rs[i].name != nil {
			n += len(*rs[i].name)
		}
		rs[i].name = &shared
	}
	return n
}

func run(k uint, n size) {
	for range 2 {
		a := make([]rec, 'a'<<k>>k)
		b := make([]rec, 1e2)
		c := make([]rec, n)
		d := make([]rec, n<<k>>k)
		fmt.Println(count(a), len(a), cap(a), count(b), len(b), count(c), len(c), count(d), len(d))
	}
}

func main() {
	run(1, 5)
	run(40, 5)
}

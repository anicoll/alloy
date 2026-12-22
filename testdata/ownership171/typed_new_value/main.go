// Command typed_new_value gives new a value, which Go 1.26 allows.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

func use(r *rec) int { return len(r.name) + r.n }

func main() {
	total := 0
	for i := range 4 {
		r := new(rec{name: "x", n: i})
		s := new(rec)
		s.n = i
		total += use(r) + use(s)
	}
	fmt.Println(total)
}

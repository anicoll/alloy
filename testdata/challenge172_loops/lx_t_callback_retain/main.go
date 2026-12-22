// lx_t_callback_retain: the visitor chosen by the caller keeps the records it
// is shown.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

func visit(names []string, f func(*rec) bool) {
	for i, w := range names {
		r := &rec{name: w, n: i}
		if !f(r) {
			break
		}
	}
}

func main() {
	var odd []*rec
	visit([]string{"a", "b", "c", "d", "e"}, func(r *rec) bool {
		if r.n%2 == 1 {
			odd = append(odd, r)
		}
		return r.n < 3
	})
	fmt.Println(odd[0].name, odd[1].name, len(odd))
}

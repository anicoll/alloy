// lx_t_varaddress_retain: the variable is declared without make or new, and
// its address outlives the round.
package main

import "fmt"

type rec struct {
	name string
	kids []int
}

func collect(names []string) (out []*rec) {
	for i, n := range names {
		var r rec
		r.name = n
		r.kids = append(r.kids, i, i*i)
		out = append(out, &r)
	}
	return
}

func main() {
	for _, r := range collect([]string{"p", "q", "s"}) {
		fmt.Println(r.name, r.kids)
	}
}

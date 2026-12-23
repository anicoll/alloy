// One instantiation copies the references to an array, the other keeps the
// slice. Both are called.
package main

import "fmt"

type rec struct{ name string }

func rows[S ~[]*rec | ~[2]*rec](n int) (out []S) {
	for i := range n {
		ps := make([]*rec, 2)
		ps[0] = &rec{name: fmt.Sprint(i)}
		ps[1] = ps[0]
		out = append(out, S(ps))
	}
	return out
}

func main() {
	for _, r := range rows[[2]*rec](3) {
		fmt.Print(r[0].name, r[1].name, " ")
	}
	for _, r := range rows[[]*rec](3) {
		fmt.Print(r[0].name, r[1].name, " ")
	}
	fmt.Println()
}

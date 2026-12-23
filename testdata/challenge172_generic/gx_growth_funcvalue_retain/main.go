// gx_growth_funcvalue_retain: the []byte instance is a function value in a slice.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

// joinRows grows one buffer per row and keeps T(buf): a copy for a string,
// the grown storage itself for a byte slice.
func joinRows[T text](rows [][]string) []T {
	var out []T
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		out = append(out, T(buf))
	}
	return out
}

func main() {
	fmt.Println(joinRows[string](rows))
	fs := []func([][]string) []raw{joinRows[raw]}
	for _, v := range fs[0](rows) {
		fmt.Println(string(v))
	}
}

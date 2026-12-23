// gx_growth_strings_safe: every instance copies the grown buffer into a string.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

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

type name string

func main() {
	fmt.Println(joinRows[string](rows))
	fmt.Println(joinRows[name](rows))
}

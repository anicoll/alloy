// gx_growth_pkgvar_retain: the []byte instance runs only as a package variable initialiser.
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

var early = func() []raw { return joinRows[raw](rows) }()

func main() {
	fmt.Println(joinRows[string](rows))
	for _, v := range early {
		fmt.Println(string(v))
	}
}

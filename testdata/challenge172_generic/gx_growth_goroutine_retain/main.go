// gx_growth_goroutine_retain: the []byte instance runs only in a goroutine that main waits for.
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
	ch := make(chan []raw)
	go func() { ch <- joinRows[raw](rows) }()
	for _, v := range <-ch {
		fmt.Println(string(v))
	}
}

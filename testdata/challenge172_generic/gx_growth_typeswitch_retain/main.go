// gx_growth_typeswitch_retain: a type switch on T decides whether the grown buffer is kept.
package main

import "fmt"

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

func pack[T string | []byte](rows [][]string) []T {
	out := make([]T, len(rows))
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		switch p := any(&out[i]).(type) {
		case *string:
			*p = string(buf)
		case *[]byte:
			*p = buf
		}
	}
	return out
}

func main() {
	fmt.Println(pack[string](rows))
	f := pack[[]byte]
	for _, v := range f(rows) {
		fmt.Println(string(v))
	}
}

// lx_g_nestedloop_safe: the inner loop declares its own buffer inside a loop
// that also grows one.
package main

import "fmt"

func main() {
	grid := [][]string{{"ab", "c"}, {"def"}, {"g", "hi", "j"}}
	for _, row := range grid {
		var outer []byte
		for _, w := range row {
			var inner []byte
			for i := range w {
				inner = append(inner, w[len(w)-1-i])
			}
			outer = append(outer, inner...)
			outer = append(outer, '|')
		}
		fmt.Println(string(outer))
	}
}

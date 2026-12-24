// yx_g_secondresult_safe: the bytes are copied into a new slice.
package main

import "fmt"

func head(g []byte, n int) []byte { return g[:n] }

func run(words []string) (int, []byte) {
	total := 0
	var first []byte
	for i, w := range words {
		var g []byte
		g = append(g, w...)
		total += int(head(g, 1)[0])
		if h := head(g, 2); i == 0 {
			first = []byte{h[1], h[0]}
		}
	}
	return total, first
}

func main() {
	total, first := run([]string{"alpha", "be", "gam", "delta"})
	fmt.Println(total, string(first))
}

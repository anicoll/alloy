// lx_b_stringcopy_safe: the buffer is filled by copy and leaves the round only
// as a string, which copies it.
package main

import "fmt"

func main() {
	words := []string{"alpha", "be", "gammas", "", "pi"}
	var out []string
	for _, w := range words {
		b := make([]byte, len(w))
		copy(b, w)
		for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
			b[i], b[j] = b[j], b[i]
		}
		out = append(out, string(b))
	}
	fmt.Println(out)
}

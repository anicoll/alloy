// lx_r_partialcopy_safe: copy fills only the front of each member, and the
// rest must read as zero.
package main

import "fmt"

func main() {
	for _, w := range []string{"wxyz", "a", "", "bcd"} {
		a := make([]byte, 5)
		copy(a, w)
		b := make([]byte, len(w)+2)
		copy(b[1:], w)
		fmt.Println(a, b)
	}
}

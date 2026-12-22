// lx_b_trimspace_retain: bytes.TrimSpace returns a view of its argument, and
// the views are kept.
package main

import (
	"bytes"
	"fmt"
)

func main() {
	lines := []string{" red ", "  tan", "sky  "}
	var out [][]byte
	for _, s := range lines {
		b := make([]byte, len(s))
		copy(b, s)
		out = append(out, bytes.TrimSpace(b))
	}
	fmt.Printf("%q\n", out)
}

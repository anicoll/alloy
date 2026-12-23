// lx_g_pairsecond_retain: two buffers are declared on one line and only the
// second is kept.
package main

import "fmt"

func main() {
	var kept [][]byte
	n := 0
	for _, r := range []string{"a-b", "cc-dd", "e-f"} {
		var l, m []byte
		l = append(l, r[:len(r)/2]...)
		m = append(m, r[len(r)/2:]...)
		n += len(l)
		kept = append(kept, m)
	}
	fmt.Printf("%d %s\n", n, kept)
}

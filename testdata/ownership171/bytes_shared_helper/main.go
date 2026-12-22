// Nothing here keeps the loop's buffer. The deep trace does not tell the two
// callers of same apart, so the shared decision declines; every check of the
// strategy itself accepts. If this program is rewritten, nothing asked for the
// decision.
package main

import "fmt"

var kept []byte

func same(b []byte) []byte { return b }

func main() {
	n := 0
	for i := range 3 {
		b := make([]byte, i+1)
		b[0] = byte(i)
		n += int(same(b)[0]) + len(b)
	}
	kept = same([]byte("abc"))
	fmt.Println(n, string(kept))
}

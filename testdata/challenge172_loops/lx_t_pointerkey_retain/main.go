// lx_t_pointerkey_retain: records are map keys by pointer, so four live
// records give four entries.
package main

import "fmt"

type rec struct{ name string }

func main() {
	seen := map[*rec]bool{}
	for _, w := range []string{"a", "b", "a", "b"} {
		r := &rec{w}
		seen[r] = true
	}
	as := 0
	for r := range seen {
		if r.name == "a" {
			as++
		}
	}
	fmt.Println(len(seen), as)
}

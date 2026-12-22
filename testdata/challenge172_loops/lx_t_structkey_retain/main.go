// lx_t_structkey_retain: the pointer is one field of a comparable struct key.
package main

import "fmt"

type rec struct{ name string }

type key struct {
	owner *rec
	n     int
}

func main() {
	seen := map[key]string{}
	for _, w := range []string{"x", "y", "z"} {
		r := &rec{w}
		seen[key{r, 1}] = w
	}
	ok := 0
	for k, w := range seen {
		if k.owner.name == w {
			ok++
		}
	}
	fmt.Println(len(seen), ok)
}

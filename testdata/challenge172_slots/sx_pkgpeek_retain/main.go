// sx_pkgpeek_retain: the accessor of the container in another package returns
// the old header.
package main

import (
	"fmt"

	"example.com/challenge172slots/sx_pkgpeek_retain/lru"
)

func main() {
	c := lru.New()
	c.Put(1, []byte("cold"))
	b := c.Peek(1)
	c.Put(1, []byte("warm"))
	fmt.Println(string(b), string(c.Peek(1)))
}

// sx_pkgcopy_safe: the accessor of the container in another package returns a
// copy.
package main

import (
	"fmt"

	"example.com/challenge172slots/sx_pkgcopy_safe/kv"
)

func main() {
	var t kv.Table
	t.Put(0, []byte("green"))
	b := t.Get(0)
	t.Put(0, []byte("amber"))
	fmt.Println(string(b), string(t.Get(0)))
}

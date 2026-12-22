// lx_g_structvalue_retain: the record is appended by value, and its copy still
// refers to the grown storage.
package main

import "fmt"

type rec struct {
	id   int
	name []byte
}

func main() {
	var recs []rec
	for i, w := range []string{"one", "two", "six"} {
		var buf []byte
		buf = append(buf, w...)
		r := rec{id: i}
		r.name = buf
		recs = append(recs, r)
	}
	for _, r := range recs {
		fmt.Print(r.id, string(r.name), " ")
	}
	fmt.Println()
}

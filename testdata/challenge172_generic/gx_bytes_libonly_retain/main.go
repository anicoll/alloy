// gx_bytes_libonly_retain: only package lib is named; the importer is built with its rewrite.
package main

import (
	"fmt"

	"example.com/challenge172generic/gx_bytes_libonly_retain/lib"
)

func main() {
	fmt.Println(lib.Names([]int{6, 4, 5}))
	r := &lib.Batch[[]byte]{}
	r.Run([]int{6, 4, 5})
	for _, v := range r.Out {
		fmt.Println(string(v))
	}
}

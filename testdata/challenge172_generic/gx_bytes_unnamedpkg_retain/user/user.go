// Package user holds the only instance that keeps the buffers.
package user

import (
	"fmt"

	"example.com/challenge172generic/gx_bytes_unnamedpkg_retain/lib"
)

type runner interface{ Run(sizes []int) }

// Show prints what the instance kept.
func Show() {
	r := &lib.Batch[[]byte]{}
	var x runner = r
	x.Run([]int{6, 4, 5})
	for _, v := range r.Out {
		fmt.Println(string(v))
	}
}

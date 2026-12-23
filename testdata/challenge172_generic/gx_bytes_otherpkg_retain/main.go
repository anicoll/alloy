// gx_bytes_otherpkg_retain: only a sibling package instantiates the loop with []byte.
package main

import (
	"fmt"

	"example.com/challenge172generic/gx_bytes_otherpkg_retain/lib"
	"example.com/challenge172generic/gx_bytes_otherpkg_retain/user"
)

func main() {
	s := &lib.Batch[string]{}
	s.Run([]int{6, 4, 5})
	fmt.Println(s.Out)
	user.Show()
}

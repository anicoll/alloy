// gx_bytes_unnamedpkg_retain: as gx_bytes_otherpkg_retain, but package user is not named on the command line.
package main

import (
	"fmt"

	"example.com/challenge172generic/gx_bytes_unnamedpkg_retain/lib"
	"example.com/challenge172generic/gx_bytes_unnamedpkg_retain/user"
)

func main() {
	s := &lib.Batch[string]{}
	s.Run([]int{6, 4, 5})
	fmt.Println(s.Out)
	user.Show()
}

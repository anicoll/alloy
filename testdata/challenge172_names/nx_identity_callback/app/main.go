package main

import (
	"fmt"

	"example.com/nx/nx_identity_callback/lib"
)

func main() {
	fmt.Println(string(lib.PickUpper([]int{4, 3, 2})))
	fmt.Println(string(lib.Pick([]int{4, 3, 2}, func(b []byte) []byte { return b })))
}

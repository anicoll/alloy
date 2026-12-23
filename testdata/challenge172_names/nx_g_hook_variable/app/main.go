package main

import (
	"fmt"

	"example.com/nx/nx_g_hook_variable/lib"
)

func main() {
	var all [][]byte
	lib.Hook = func(b []byte) { all = append(all, b) }
	lib.Each([]string{"abcdefgh", "ijk", "l"})
	for _, b := range all {
		fmt.Println(string(b))
	}
}

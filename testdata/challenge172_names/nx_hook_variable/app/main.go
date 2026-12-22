package main

import (
	"fmt"

	"example.com/nx/nx_hook_variable/lib"
)

func main() {
	var all [][]byte
	lib.Hook = func(b []byte) { all = append(all, b) }
	lib.Each([]int{3, 3, 2})
	for _, b := range all {
		fmt.Println(string(b))
	}
}

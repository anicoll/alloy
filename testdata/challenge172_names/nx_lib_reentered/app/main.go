package main

import (
	"fmt"

	"example.com/nx/nx_lib_reentered/lib"
)

func main() {
	fmt.Println(lib.Sum([]int{3, 3, 2}))
	fmt.Println(lib.Each([]int{3, 3, 2}, func(i int) {
		fmt.Println(i, lib.Sum([]int{2, 2, 2, 2}))
	}))
}

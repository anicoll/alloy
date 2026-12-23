// nx_line_two_packages: two packages carry the same line directive and the same function name; only the second keeps.
package main

import (
	"fmt"

	"example.com/nx/nx_line_two_packages/x/work"
	other "example.com/nx/nx_line_two_packages/y/work"
)

func main() {
	fmt.Println(work.Run([]int{2, 2, 1}))
	fmt.Println(other.Run([]int{2, 2, 1}))
}

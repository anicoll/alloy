// nx_basename_no_line: no directive: both packages have the same name, file name, function name and offsets, and only the second keeps.
package main

import (
	"fmt"

	"example.com/nx/nx_basename_no_line/x/work"
	other "example.com/nx/nx_basename_no_line/y/work"
)

func main() {
	fmt.Println(work.Run([]int{2, 2, 1}))
	fmt.Println(other.Run([]int{2, 2, 1}))
}

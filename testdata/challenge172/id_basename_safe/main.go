// id_basename_safe: packages left and right have identical work.go files.
package main

import (
	"example.com/challenge172/id_basename_safe/left"
	"example.com/challenge172/id_basename_safe/right"
	"fmt"
)

func main() {
	fmt.Println(left.Work([]int{40, 33, 48}), right.Work([]int{40, 33, 48}))
}

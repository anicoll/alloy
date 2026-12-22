package main

import (
	"fmt"

	dot "example.com/ux/hidden/.work"
	under "example.com/ux/hidden/_work"
	"example.com/ux/hidden/work"
)

func main() {
	sizes := []int{48, 40, 33, 48}
	fmt.Println(under.Work(sizes), dot.Work(sizes), work.Work(sizes))
	fmt.Println(string(under.Held[:4]), len(dot.Held), len(work.Held))
}

package main

import (
	"fmt"

	plus "example.com/ux/plus/a+b"
	dash "example.com/ux/plus/a-b"
	under "example.com/ux/plus/a_b"
	tilde "example.com/ux/plus/a~b"
)

func main() {
	sizes := []int{24, 20, 18, 24}
	fmt.Println(plus.Work(sizes), tilde.Work(sizes), dash.Work(sizes), under.Work(sizes))
	fmt.Println(string(plus.Held), len(tilde.Held), len(dash.Held), len(under.Held))
}

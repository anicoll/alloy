package main

import (
	"fmt"
	"strings"
)

func main() {
	if true {
		parts := strings.Fields("a b")
		parts = append(parts, "c")
		fmt.Println(parts)
	}
}

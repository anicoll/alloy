package main

import (
	"fmt"
	"strings"
)

func main() {
	switch {
	default:
		parts := strings.Fields("a b")
		parts = append(parts, "c")
		fmt.Println(parts)
	}
}

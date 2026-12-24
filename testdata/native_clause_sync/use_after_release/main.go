package main

import "fmt"

func main() {
	b := make([]byte, 4)
	c := b[1:]
	b = nil // the program gives up its buffer
	switch len(c) {
	case 3:
		b := c // another variable of the same name
		fmt.Println(b[0])
	}
}

package main

import (
	"fmt"

	"example.com/nx/nx_g_lib_unseen_capacity/lib"
)

type peek struct{}

func (peek) Put(b []byte) {
	past := 0
	for _, c := range b[len(b):cap(b)] {
		past += int(c)
	}
	fmt.Println(string(b), past)
}

func main() { lib.Each([]string{"abcdefgh", "ijk", "l"}, peek{}) }

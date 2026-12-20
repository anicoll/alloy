package main

import (
	"fmt"
	byte "strings"
)

func f(ms []string) int {
	t := 0
	for _, m := range ms {
		buf := make([]uint8, len(m))
		copy(buf, m)
		for _, c := range buf {
			t += int(c)
		}
	}
	return t
}

func main() {
	fmt.Println(f([]string{"ab", "cde"}), byte.ToUpper("x"))
}

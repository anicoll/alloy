package main

import (
	"fmt"
	. "strings"
)

func f(ms []string) int {
	t := 0
	for _, m := range ms {
		buf := make([]byte, len(m))
		copy(buf, m)
		for _, c := range buf {
			t += int(c)
		}
	}
	return t
}

func main() {
	fmt.Println(f([]string{"ab", "cde"}), ToUpper("x"))
}

// lx_t_strings_safe: a slice of strings filled, joined by hand and dropped in
// each round.
package main

import (
	"fmt"
	"strings"
)

func main() {
	rows := []string{"a b c", "dd", "e f"}
	for _, r := range rows {
		parts := make([]string, 1+strings.Count(r, " "))
		k := 0
		for _, c := range r {
			if c == ' ' {
				k++
				continue
			}
			parts[k] += string(c)
		}
		out := ""
		for j := len(parts) - 1; j >= 0; j-- {
			out += parts[j] + ","
		}
		fmt.Println(out, len(parts))
	}
}

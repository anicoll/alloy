// yx_g_secondcall_safe: note keeps a string, which is a copy.
package main

import "fmt"

var notes []string

func note(g []byte, keep bool) int {
	if keep {
		notes = append(notes, string(g))
	}
	return len(g)
}

func run(words []string) int {
	total := 0
	for i, w := range words {
		var g []byte
		g = append(g, w...)
		g = append(g, byte('0'+i))
		total += note(g, false)
		total += note(g, i != 1)
	}
	return total
}

func main() {
	fmt.Println(run([]string{"alpha", "be", "gam", "delta"}))
	for _, n := range notes {
		fmt.Println(n)
	}
}

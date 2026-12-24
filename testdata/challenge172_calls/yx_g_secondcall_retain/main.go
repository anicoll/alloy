// yx_g_secondcall_retain: the second of two calls to note keeps the grown buffer.
package main

import "fmt"

var notes [][]byte

func note(g []byte, keep bool) int {
	if keep {
		notes = append(notes, g)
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
		fmt.Println(string(n))
	}
}

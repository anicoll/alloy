// yx_g_twice_safe: two calls to one callee that only reads, before and after the buffer grows.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(words []string) int {
	total := 0
	for _, w := range words {
		var g []byte
		g = append(g, w...)
		total += sum(g)
		g = append(g, '!')
		total += sum(g)
	}
	return total
}

func main() { fmt.Println(run([]string{"alpha", "be", "gam", "delta"})) }

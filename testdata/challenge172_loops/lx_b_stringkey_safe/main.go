// lx_b_stringkey_safe: a map indexed by string(b) copies the bytes when it
// stores a new key.
package main

import "fmt"

func main() {
	words := []string{"go", "to", "go", "at", "to", "go"}
	count := map[string]int{}
	for _, w := range words {
		b := make([]byte, len(w))
		for i := range b {
			b[i] = w[i] - 32
		}
		count[string(b)]++
	}
	fmt.Println(count["GO"], count["TO"], count["AT"], len(count))
}

// The test file declares a function named copy. The package has one scope, so in
// the test build run calls it in place of the builtin.
package main

import "fmt"

func run(words []string) (total int) {
	for _, w := range words {
		b := make([]byte, 8)
		n := copy(b, w)
		total = total*3 + int(b[n-1])
	}
	return total
}

func main() { fmt.Println(run([]string{"aaaa", "bb", "cccc"})) }

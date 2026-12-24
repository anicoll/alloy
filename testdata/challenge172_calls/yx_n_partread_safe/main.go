// yx_n_partread_safe: a part of the buffer is read after the last use of the buffer itself. Outside a loop, so only the analyser plans a release.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(n int) int {
	b := make([]byte, n)
	b[2] = 7
	part := b[1:3]
	total := 0
	total += sum(b)
	total += 10 * sum(part)
	return total
}

func main() { fmt.Println(run(40), run(50)) }

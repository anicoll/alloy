// yx_g_secondresult_retain: the result of the second call to head in round 0 outlives the round.
package main

import "fmt"

func head(g []byte, n int) []byte { return g[:n] }

func run(words []string) (int, []byte) {
	total := 0
	var first []byte
	for i, w := range words {
		var g []byte
		g = append(g, w...)
		total += int(head(g, 1)[0])
		if h := head(g, 2); i == 0 {
			first = h
		}
	}
	return total, first
}

func main() {
	total, first := run([]string{"alpha", "be", "gam", "delta"})
	fmt.Println(total, string(first))
}

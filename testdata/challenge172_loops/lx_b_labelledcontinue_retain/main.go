// lx_b_labelledcontinue_retain: the best row is saved just before a labelled
// continue leaves the inner loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{5, 6, 5, 6}
	var best []byte
outer:
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+3*i))
		for _, x := range b {
			if x == 'g' {
				best = b
				continue outer
			}
		}
		b[0] = '-'
	}
	fmt.Println(string(best))
}

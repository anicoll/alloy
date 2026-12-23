// lx_b_clauseloop_safe: a three-clause loop whose buffer is only indexed and
// measured.
package main

import "fmt"

func run(rounds int) (t int) {
	for i := 0; i < rounds; i++ {
		b := make([]byte, 40-9*i)
		for j := i; j < len(b); j += 3 {
			b[j] += byte(j + i)
		}
		for j := range b {
			t += (j + 1) * int(b[j])
		}
		t += 100000*len(b) + 1000*cap(b)
	}
	return t
}

func main() { fmt.Println(run(4)) }

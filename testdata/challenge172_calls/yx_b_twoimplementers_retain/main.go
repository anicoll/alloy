// yx_b_twoimplementers_retain: give is called twice with the buffer and only the second taker keeps it.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type taker interface{ take([]byte) int }

type counter struct{ n int }

func (c *counter) take(b []byte) int { c.n += len(b); return c.n }

type keeper struct{ got []byte }

func (k *keeper) take(b []byte) int { k.got = b; return len(b) }

func give(t taker, b []byte) int { return t.take(b) }

func run(sizes []int, k *keeper) int {
	total := 0
	c := &counter{}
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		total += give(c, b)
		if i == 1 {
			total += give(k, b)
		}
	}
	return total
}

func main() {
	k := &keeper{}
	fmt.Println(run([]int{5, 3, 6, 4}, k))
	fmt.Println(string(k.got))
}

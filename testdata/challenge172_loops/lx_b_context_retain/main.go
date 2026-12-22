// lx_b_context_retain: a chain of contexts holds one buffer per round.
package main

import (
	"context"
	"fmt"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type key int

func main() {
	sizes := []int{3, 3, 3}
	ctx := context.Background()
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+9*i))
		ctx = context.WithValue(ctx, key(i), b)
	}
	for i := range sizes {
		fmt.Println(string(ctx.Value(key(i)).([]byte)))
	}
}

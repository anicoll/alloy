// lx_b_genericiface_retain: one instantiation of a generic container keeps its
// values and is reached through an interface.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type sink[T any] interface{ put(T) int }

type counter[T any] struct{ n int }

func (c *counter[T]) put(T) int { c.n++; return c.n }

type keeper[T any] struct{ all []T }

func (k *keeper[T]) put(v T) int { k.all = append(k.all, v); return len(k.all) }

func feed(s sink[[]byte], sizes []int) int {
	t := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		t += s.put(b)
	}
	return t
}

func main() {
	k := &keeper[[]byte]{}
	fmt.Println(feed(&counter[[]byte]{}, []int{3, 3}), feed(k, []int{3, 4, 3}))
	for _, b := range k.all {
		fmt.Println(string(b))
	}
}

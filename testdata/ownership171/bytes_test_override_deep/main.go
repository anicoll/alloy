// As bytes_test_override, with the overridden method two levels of embedding
// below the type of the call, which is in a callee. The method that hides it is
// on the type in between, by an alias.
package main

import "fmt"

type base struct{ n int }

func (b *base) take(p []byte) { b.n += len(p) }

type middle[T any] struct {
	of T
	*base
}

type (
	inner = outer
	outer struct{ middle[int] }
	meter struct {
		name string
		inner
	}
)

func pass(m *meter, p []byte) { m.take(p) }

func run(m *meter, sizes []int) (total int) {
	for i, n := range sizes {
		b := make([]byte, n)
		for j := range b {
			b[j] = byte('a' + i)
		}
		pass(m, b)
		total = total*3 + int(b[n-1])
	}
	return total
}

func newMeter() *meter {
	m := &meter{}
	m.base = &base{}
	return m
}

func main() { fmt.Println(run(newMeter(), []int{8, 5, 8})) }

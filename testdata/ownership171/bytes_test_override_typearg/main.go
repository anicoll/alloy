// As bytes_test_override. The call is on a type parameter, and meter is its type
// argument.
package main

import "fmt"

type base struct{ n int }

func (b *base) take(p []byte) { b.n += len(p) }

type meter struct{ base }

func pass[M interface{ take([]byte) }](m M, p []byte) { m.take(p) }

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

func main() { fmt.Println(run(&meter{}, []int{8, 5, 8})) }

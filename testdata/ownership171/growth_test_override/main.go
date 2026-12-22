// The test file declares meter.take, which hides base.take in the test build.
package main

import "fmt"

type base struct{ n int }

func (b *base) take(p []byte) { b.n += len(p) }

type meter struct{ base }

func run(m *meter, sizes []int) (total int) {
	for i, n := range sizes {
		var b []byte
		for range n {
			b = append(b, byte('a'+i))
		}
		m.take(b)
		total = total*3 + int(b[n-1])
	}
	return total
}

func main() { fmt.Println(run(&meter{}, []int{8, 5, 8})) }

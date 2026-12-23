// The test file declares meter.take, which hides base.take in the test build.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

type base struct{ n int }

func (b *base) take(r *rec) { b.n += r.n }

type meter struct{ base }

func run(m *meter, names []string) (total int) {
	for i, name := range names {
		r := &rec{name: name}
		r.n = i
		m.take(r)
		total = total*3 + len(r.name) + r.n
	}
	return total
}

func main() { fmt.Println(run(&meter{}, []string{"a", "bb", "ccc"})) }

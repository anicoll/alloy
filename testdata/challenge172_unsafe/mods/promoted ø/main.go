package main

import "fmt"

type base struct{ n int }

func (b *base) take(p []byte) { b.n += len(p) }

// meter has no take of its own here: m.take is base.take.
type meter struct{ base }

func run(m *meter, rows []string) int {
	total := 0
	for _, row := range rows {
		var buf []byte
		for _, r := range row {
			buf = append(buf, byte(r), '.')
		}
		m.take(buf)
		total = total*3 + tally(buf)
	}
	return total
}

func main() {
	m := &meter{}
	fmt.Println(run(m, []string{"abcdefgh", "ijklmnop", "qrst"}), m.n)
}

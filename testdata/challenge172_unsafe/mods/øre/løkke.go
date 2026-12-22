package main

import "fmt"

type sink interface{ take(b []byte) }

type counter struct{ n int }

func (c *counter) take(b []byte) { c.n += len(b) }

func run[S sink](s S, rows []string) int {
	total := 0
	for _, row := range rows {
		var buf []byte
		for _, r := range row {
			buf = append(buf, byte(r), '.')
		}
		s.take(buf)
		total = total*3 + tally(buf)
	}
	return total
}

func main() {
	c := &counter{}
	fmt.Println(run(c, []string{"abcdefgh", "ijklmnop", "qrst"}), c.n)
}

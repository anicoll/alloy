// ux_bytes_len_source_moves_safe: len(next()) and copy(b, next()) see
// different sources, so the copy may be shorter than the buffer and the
// rest must read as zero.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type queue struct {
	at   int
	rows []string
}

func (q *queue) next() string {
	r := q.rows[q.at]
	q.at++
	return r
}

func run(q *queue) int {
	total := 0
	for q.at < len(q.rows) {
		b := make([]byte, len(q.next()))
		copy(b, q.next())
		total = total*3 + tally(b)
	}
	return total
}

func main() {
	fmt.Println(run(&queue{rows: []string{"a long first row", "another long row", "sixteen letters!", "short", "sixteen letters.", ""}}))
}

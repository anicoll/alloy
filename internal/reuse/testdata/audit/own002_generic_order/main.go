package main

import "fmt"

type Sink interface{ Put([]byte) }

type Count struct{ n int }

func (c *Count) Put(b []byte) { c.n += int(b[0]) }

type Store struct{ rows [][]byte }

func (s *Store) Put(b []byte) { s.rows = append(s.rows, b) }

func Feed[S Sink](s S, n int) {
	for i := 0; i < n; i++ {
		line := make([]byte, 2)
		line[0] = byte('a' + i)
		s.Put(line)
	}
}

func main() {
	st := &Store{}
	c := &Count{}
	Feed(st, 3) // retaining instantiation FIRST this time
	Feed(c, 3)
	fmt.Println(string(st.rows[0]), string(st.rows[1]), string(st.rows[2]), c.n)
}

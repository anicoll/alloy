// lx_b_embeddediface_retain: the retaining method is promoted from an embedded
// pointer and called through an interface.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type journal struct{ rows [][]byte }

func (j *journal) Log(b []byte) { j.rows = append(j.rows, b[1:]) }

type server struct {
	name string
	*journal
}

type logger interface{ Log([]byte) }

func work(l logger, sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+5*i))
		l.Log(b)
	}
}

func main() {
	s := server{"s", &journal{}}
	work(s, []int{4, 4, 4})
	for _, r := range s.rows {
		fmt.Println(string(r))
	}
}

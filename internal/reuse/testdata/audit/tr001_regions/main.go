package main

import "fmt"

type Sink interface{ Take([]byte) }
type Keep struct{ got [][]byte }

func (k *Keep) Take(b []byte) { k.got = append(k.got, b) }

type Drop struct{ n int }

func (d *Drop) Take(b []byte) { d.n += len(b) }

func run[S Sink](s S, n int) {
	for i := 0; i < n; i++ {
		a := make([]byte, 2)
		b := make([]byte, 2)
		a[0], b[0] = byte('a'+i), byte('A'+i)
		s.Take(a)
		s.Take(b)
	}
}

func main() {
	d := &Drop{}
	k := &Keep{}
	run(d, 3)
	run(k, 3)
	for _, g := range k.got {
		fmt.Println(string(g[:1]))
	}
	fmt.Println(d.n)
}

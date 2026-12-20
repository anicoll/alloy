package main

import "fmt"

type Sink interface{ Take([]byte) }
type Keep struct{ got [][]byte }

func (k *Keep) Take(b []byte) { k.got = append(k.got, b) }

type Drop struct{ n int }

func (d *Drop) Take(b []byte) { d.n += len(b) }

func run[S Sink](s S, msgs []string) {
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		s.Take(buf)
	}
}

func main() {
	d := &Drop{}
	k := &Keep{}
	run(d, []string{"aa", "bb"})
	run(k, []string{"aa", "bb", "cc"})
	for _, g := range k.got {
		fmt.Println(string(g))
	}
	fmt.Println(d.n)
}

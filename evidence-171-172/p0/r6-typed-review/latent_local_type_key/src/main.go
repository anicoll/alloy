package main

import "fmt"

type block interface{ ~[4]byte | ~*[4]byte }

type box[E block] struct{ kept []E }

func (b *box[E]) put(p []byte) { b.kept = append(b.kept, E(p)) }

func (b *box[E]) show() {
	for _, k := range b.kept {
		switch k := any(k).(type) {
		case [4]byte:
			fmt.Print(string(k[:2]), " ")
		case *[4]byte:
			fmt.Print(string(k[:2]), " ")
		}
	}
	fmt.Println()
}

type putter[L any] interface {
	*L
	put([]byte)
	show()
}

type sink[L any, P putter[L]] struct{ l L }

func (s *sink[L, P]) run(n int) {
	for i := range 3 {
		b := make([]byte, n)
		b[0], b[1] = 'a'+byte(i), '!'
		P(&s.l).put(b)
	}
	P(&s.l).show()
}

type job[E block] struct{}

// L is another type in every instantiation, with one name and one position.
func (job[E]) run() {
	type L struct{ box[E] }
	new(sink[L, *L]).run(100)
}

func main() {
	job[[4]byte]{}.run()
	var r interface{ run() } = job[*[4]byte]{}
	r.run()
}

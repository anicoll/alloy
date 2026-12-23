// gx_bytes_assert_retain: any(b).(T) succeeds for one instance only.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type job interface{ run(sizes []int) }

type only[T any] struct{ got []T }

func (o *only[T]) run(sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if v, ok := any(b).(T); ok {
			o.got = append(o.got, v)
		}
	}
}

func main() {
	sizes := []int{6, 4, 5}
	s := &only[string]{}
	s.run(sizes)
	fmt.Println(len(s.got))
	o := &only[[]byte]{}
	jobs := map[int]job{1: o}
	jobs[1].run(sizes)
	for _, v := range o.got {
		fmt.Println(string(v))
	}
}

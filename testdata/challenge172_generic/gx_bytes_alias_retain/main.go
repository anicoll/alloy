// gx_bytes_alias_retain: the []byte instance is spelt through a generic alias.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type work[K comparable, T text] struct{ out map[K][]T }

type rawJob[K comparable] = work[K, raw]

func (w work[K, T]) Do(k K, sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		w.out[k] = append(w.out[k], T(b))
	}
}

type doer interface{ Do(k int, sizes []int) }

func main() {
	sizes := []int{6, 4, 5}
	s := work[int, string]{out: map[int][]string{}}
	s.Do(1, sizes)
	fmt.Println(s.out[1])
	r := rawJob[int]{out: map[int][]raw{}}
	var d doer = r
	d.Do(1, sizes)
	for _, v := range r.out[1] {
		fmt.Println(string(v))
	}
}

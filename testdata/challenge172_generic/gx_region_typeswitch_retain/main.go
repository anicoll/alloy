// gx_region_typeswitch_retain: a type switch on T swaps in the second buffer.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func swap[T string | []byte](sizes []int, out *[]T) {
	for i, n := range sizes {
		a := make([]byte, n)
		c := make([]byte, n)
		fill(a, byte('a'+i))
		copy(c, a)
		c[0] = '-'
		var v T
		switch p := any(&v).(type) {
		case *string:
			*p = string(c)
		case *[]byte:
			*p = c
		}
		*out = append(*out, v)
	}
}

func call[T any](f func([]int, *[]T), sizes []int) []T {
	var out []T
	f(sizes, &out)
	return out
}

func main() {
	sizes := []int{6, 4, 5}
	var s []string
	swap(sizes, &s)
	fmt.Println(s)
	for _, v := range call(swap[[]byte], sizes) {
		fmt.Println(string(v))
	}
}

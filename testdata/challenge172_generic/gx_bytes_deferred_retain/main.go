// gx_bytes_deferred_retain: the []byte instance runs only as a deferred function value.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

// each keeps T(b) for every buffer: a string conversion copies the bytes, a
// []byte conversion shares the storage.
func each[T text](sizes []int) {
	var out []T
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		out = append(out, T(b))
	}
	for _, v := range out {
		fmt.Println(string(v))
	}
}

func later(f func([]int), sizes []int) {
	defer f(sizes)
	fmt.Println("before")
}

func main() {
	sizes := []int{6, 4, 5}
	each[string](sizes)
	later(each[raw], sizes)
}

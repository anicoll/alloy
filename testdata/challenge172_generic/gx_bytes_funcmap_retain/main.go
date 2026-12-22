// gx_bytes_funcmap_retain: the []byte instance is a function value in a package-level map.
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

var table = map[string]func([]int){"text": each[string], "raw": each[raw]}

func main() {
	sizes := []int{6, 4, 5}
	each[string](sizes)
	table["raw"](sizes)
}

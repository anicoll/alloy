// gx_bytes_callback_retain: a callback with a generic parameter receives the converted buffer.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func walk[T text](sizes []int, visit func(T)) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		visit(T(b))
	}
}

func main() {
	sizes := []int{6, 4, 5}
	walk(sizes, func(s string) { fmt.Println(s) })
	var kept []raw
	walk(sizes, func(v raw) { kept = append(kept, v) })
	for _, v := range kept {
		fmt.Println(string(v))
	}
}

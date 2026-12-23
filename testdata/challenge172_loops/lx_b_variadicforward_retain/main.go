// lx_b_variadicforward_retain: the variadic slice is forwarded twice and its
// element is returned to the caller.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func last(vs ...[]byte) []byte { return vs[len(vs)-1] }

func outer(vs ...[]byte) []byte { return last(vs...) }

func main() {
	sizes := []int{5, 5, 5}
	var rows [3][]byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+9*i))
		rows[i] = outer(nil, b)
	}
	fmt.Println(string(rows[0]), string(rows[1]), string(rows[2]))
}

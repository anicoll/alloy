// gx_bytes_init_retain: the []byte instance runs only in init, through a registry.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

var early []raw

var hooks []func()

func collect[T text](sizes []int, dst *[]T) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		*dst = append(*dst, T(b))
	}
}

func init() {
	hooks = append(hooks, func() { collect([]int{6, 4, 5}, &early) })
}

func init() {
	for _, h := range hooks {
		h()
	}
}

func main() {
	var s []string
	collect([]int{6, 4, 5}, &s)
	fmt.Println(s)
	for _, v := range early {
		fmt.Println(string(v))
	}
}

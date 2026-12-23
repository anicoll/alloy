// lx_g_nilcallee_retain: a helper reports whether the buffer is nil, which is
// true in every round that appends nothing.
package main

import "fmt"

func describe(b []byte) string {
	if b == nil {
		return "nil"
	}
	return fmt.Sprint(len(b))
}

func main() {
	rows := []string{"ab", "", "c", ""}
	for _, r := range rows {
		var buf []byte
		for i := range r {
			buf = append(buf, r[i])
		}
		fmt.Println(describe(buf))
	}
}

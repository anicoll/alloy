// lx_g_varpointer_retain: pointers to the declared variable are kept, and each
// round declares a new one.
package main

import "fmt"

func main() {
	var ps []*[]byte
	for i := range 3 {
		var buf []byte
		buf = append(buf, byte('a'+i))
		ps = append(ps, &buf)
	}
	*ps[0] = append(*ps[0], 'z')
	for _, p := range ps {
		fmt.Print(string(*p), " ")
	}
	fmt.Println()
}

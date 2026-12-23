// lx_g_mapvalue_retain: a view of the grown buffer is a map value read after
// the loop.
package main

import "fmt"

func index(lines []string) map[int][]byte {
	m := map[int][]byte{}
	for i, l := range lines {
		var buf []byte
		for j := len(l) - 1; j >= 0; j-- {
			buf = append(buf, l[j])
		}
		m[i] = buf[:len(l)-1]
	}
	return m
}

func main() {
	m := index([]string{"stop", "live", "drab"})
	fmt.Println(string(m[0]), string(m[1]), string(m[2]))
}

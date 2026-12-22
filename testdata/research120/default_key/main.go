// Command default_key: a callee keeps each iteration's buffer only as a
// pointer map key (OWN-004, default byte-buffer reuse).
package main

import "fmt"

var m = map[*byte]int{}

func remember(b []byte, i int) { m[&b[0]] = i }

func main() {
	for i := 0; i < 3; i++ {
		b := make([]byte, 40000+i-i)
		b[0] = byte('a' + i)
		remember(b, i)
	}
	out := make([]rune, len(m))
	for p, i := range m {
		out[i] = rune(*p)
	}
	fmt.Println(string(out), len(m))
}

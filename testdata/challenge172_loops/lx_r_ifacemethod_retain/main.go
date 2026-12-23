// lx_r_ifacemethod_retain: a method called through an interface stores its
// second argument.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type codec interface{ encode(dst, src []byte) int }

type saver struct{ last [][]byte }

func (s *saver) encode(dst, src []byte) int {
	s.last = append(s.last, src)
	return copy(dst, src)
}

type plain struct{}

func (plain) encode(dst, src []byte) int { return copy(dst, src) }

func run(c codec) (t int) {
	for i, n := range []int{3, 4, 3} {
		dst := make([]byte, n-1)
		src := make([]byte, n)
		fill(src, byte('a'+4*i))
		t += c.encode(dst, src) * int(dst[0]-'a'+1)
	}
	return t
}

func main() {
	s := &saver{}
	fmt.Println(run(plain{}), run(s))
	fmt.Printf("%s\n", s.last)
}

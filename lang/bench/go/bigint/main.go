package main

import (
	"fmt"
	"strings"
)

const base = 1000000000

type big []uint32 // least significant first

func (a big) add(b big) big {
	out := make(big, 0, max(len(a), len(b))+1)
	carry := uint32(0)
	for i := 0; i < max(len(a), len(b)); i++ {
		s := carry
		if i < len(a) {
			s += a[i]
		}
		if i < len(b) {
			s += b[i]
		}
		carry = 0
		if s >= base {
			s -= base
			carry = 1
		}
		out = append(out, s)
	}
	if carry > 0 {
		out = append(out, carry)
	}
	return out
}

func (a big) scale(k int) big {
	carry := uint64(0)
	for i, x := range a {
		v := uint64(x)*uint64(k) + carry
		a[i] = uint32(v % base)
		carry = v / base
	}
	if carry > 0 {
		a = append(a, uint32(carry))
	}
	return a
}

func (a big) mul(b big) big {
	out := make(big, len(a)+len(b))
	for i := range a {
		carry, x := uint64(0), uint64(a[i])
		for j := range b {
			v := x*uint64(b[j]) + uint64(out[i+j]) + carry
			out[i+j] = uint32(v % base)
			carry = v / base
		}
		out[i+len(b)] = uint32(carry)
	}
	for len(out) > 1 && out[len(out)-1] == 0 {
		out = out[:len(out)-1]
	}
	return out
}

func (a big) String() string {
	var b strings.Builder
	fmt.Fprint(&b, a[len(a)-1])
	for i := len(a) - 2; i >= 0; i-- {
		fmt.Fprintf(&b, "%09d", a[i])
	}
	return b.String()
}

func show(s string) {
	n := 0
	for i := 0; i < len(s); i++ {
		n += int(s[i] - '0')
	}
	fmt.Println(len(s), n)
}

func main() {
	f := big{1}
	for i := 2; i <= 5000; i++ {
		f = f.scale(i)
	}
	show(f.String())
	a, b := big{0}, big{1}
	for i := 0; i < 30000; i++ {
		a, b = b, a.add(b)
	}
	show(b.String())
	p := f.mul(b)
	for i := 0; i < 15; i++ {
		p = f.mul(b.add(p))
		p = p[:min(len(p), 3000)]
	}
	show(p.String())
}

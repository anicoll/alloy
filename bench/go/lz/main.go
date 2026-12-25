package main

import (
	"bytes"
	"fmt"
)

func hash4(b []byte) uint32 {
	v := uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
	return v * 2654435761 >> 16
}

func putLen(out []byte, x int) []byte {
	for x >= 128 {
		out = append(out, byte(x&127|128))
		x >>= 7
	}
	return append(out, byte(x))
}

func compress(src []byte) []byte {
	out := []byte{}
	table := make([]int, 65536)
	lit, i := 0, 0
	for i+4 <= len(src) {
		h := hash4(src[i : i+4])
		cand := table[h] - 1
		table[h] = i + 1
		if cand >= 0 && i-cand < 65536 && src[cand] == src[i] && src[cand+1] == src[i+1] && src[cand+2] == src[i+2] && src[cand+3] == src[i+3] {
			n := 4
			for i+n < len(src) && src[cand+n] == src[i+n] {
				n++
			}
			out = putLen(out, i-lit)
			out = append(out, src[lit:i]...)
			out = putLen(out, n)
			out = putLen(out, i-cand)
			i += n
			lit = i
		} else {
			i++
		}
	}
	out = putLen(out, len(src)-lit)
	return append(out, src[lit:]...)
}

func getLen(src []byte, at int) (int, int) {
	n := 0
	for shift := 0; ; shift += 7 {
		b := src[at]
		at++
		n |= int(b&127) << shift
		if b < 128 {
			return n, at
		}
	}
}

func decompress(src []byte) []byte {
	out := []byte{}
	at := 0
	for at < len(src) {
		var n, m, dist int
		n, at = getLen(src, at)
		out = append(out, src[at:at+n]...)
		at += n
		if at >= len(src) {
			break
		}
		m, at = getLen(src, at)
		dist, at = getLen(src, at)
		start := len(out) - dist
		for k := 0; k < m; k++ {
			out = append(out, out[start+k])
		}
	}
	return out
}

func main() {
	words := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta"}
	data := []byte{}
	x := 42
	for len(data) < 4000000 {
		x = (x*1103515245 + 12345) % 2147483648
		data = append(data, words[(x>>8)%len(words)]...)
		if x>>12&7 == 0 {
			data = append(data, byte(x>>16))
		}
		data = append(data, ' ')
	}
	size := 0
	for round := 0; round < 5; round++ {
		packed := compress(data)
		size += len(packed)
		if !bytes.Equal(decompress(packed), data) {
			panic("wrong bytes")
		}
	}
	fmt.Println(len(data), size)
}

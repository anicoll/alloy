// The positive control: every use of a buffer ends with its iteration.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

// lines copies the buffer in every instantiation, and each one is called.
func lines[T text](in []T) (out []string) {
	for _, s := range in {
		b := make([]byte, len(s))
		copy(b, s)
		b[0] ^= 32
		out = append(out, string(b))
	}
	return out
}

func sum(b []byte) (n int) {
	for _, x := range b {
		n += int(x)
	}
	return n
}

func main() {
	var log []byte
	seen := map[string]int{}
	for i := 1; i <= 3; i++ {
		b := make([]byte, i+1)
		c := make([]byte, 2*i)
		zero := sum(b) + sum(c)
		for j := range b {
			b[j] = byte('a' + i)
		}
		copy(c, b)
		log = append(log, b...)
		seen[string(c)] = sum(b) + zero
	}
	fmt.Println(string(log), len(seen), seen["bb"])
	fmt.Println(lines([]string{"abc", "de"}), lines([][]byte{{'x'}, {'y', 'z'}}))
}

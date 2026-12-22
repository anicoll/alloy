// nx_len_negative: the third length is negative: the make panics and the earlier rounds still print.
package main

import "fmt"

func run(sizes []int) (err any) {
	defer func() { err = recover() }()
	for _, n := range sizes {
		buf := make([]byte, n)
		fmt.Println(len(buf), show(buf))
		fill(buf, 'x')
	}
	return nil
}

func main() { fmt.Println(run([]int{3, 2, -1, 4})) }

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

// show renders a zero byte as a dot.
func show(b []byte) string {
	s := ""
	for _, c := range b {
		if c == 0 {
			s += "."
		} else {
			s += string(rune(c))
		}
	}
	return s
}

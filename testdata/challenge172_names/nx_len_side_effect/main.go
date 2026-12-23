// nx_len_side_effect: the length expression counts its own calls and must run once per round.
package main

import "fmt"

type counter struct{ calls int }

func (c *counter) next() int {
	c.calls++
	return c.calls
}

func run(c *counter) {
	for range 4 {
		buf := make([]byte, c.next())
		fmt.Println(len(buf), show(buf))
		fill(buf, 'x')
	}
	fmt.Println(c.calls)
}

func main() { run(&counter{}) }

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

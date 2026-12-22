// nx_r_src_call_twice: the function that gives the length gives a shorter row to the copy.
package main

import "fmt"

type feed struct {
	rows []string
	at   int
}

func (f *feed) next() string {
	f.at++
	return f.rows[f.at-1]
}

func run(f *feed) {
	for range 2 {
		a := make([]byte, len(f.next()))
		copy(a, f.next())
		b := make([]byte, len(f.next()))
		copy(b, f.next())
		fmt.Println(show(a), show(b))
		fill(a, 'x')
		fill(b, 'y')
	}
}

func main() { run(&feed{rows: []string{"abcd", "ef", "ghij", "k", "lmno", "p", "qrst", "uv"}}) }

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

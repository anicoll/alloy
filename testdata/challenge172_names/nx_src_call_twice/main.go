// nx_src_call_twice: next returns a longer row for the length than for the copy.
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
	for range 3 {
		buf := make([]byte, len(f.next()))
		copy(buf, f.next())
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run(&feed{rows: []string{"abcdef", "gh", "ijklm", "n", "opqr", "stu"}}) }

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

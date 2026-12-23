// nx_g_outer_name: the loop variable buf shadows an outer buf that must not grow.
package main

import "fmt"

func run(rows []string) {
	buf := []byte("outer")
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(len(buf), show(buf))
	}
	fmt.Println(show(buf))
}

func main() { run([]string{"abcdefgh", "ijk", "l"}) }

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

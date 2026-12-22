// nx_r_range_stops: both fills stop at a comma.
package main

import "fmt"

func upTo(dst []byte, src string) {
	for i := range src {
		if src[i] == ',' {
			return
		}
		dst[i] = src[i]
	}
}

func run(rows []string) {
	for _, src := range rows {
		a := make([]byte, len(src))
		b := make([]byte, len(src))
		upTo(a, src)
		upTo(b, src[1:])
		fmt.Println(show(a), show(b))
	}
}

func main() { run([]string{"abcdef", "gh,ijk", "l,m"}) }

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

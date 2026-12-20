package main

import "fmt"

func g[nil any](x nil) nil { return x }

func f(ms []string) int {
	t := 0
	for _, m := range ms {
		buf := make([]byte, len(m))
		copy(buf, m)
		for _, c := range buf {
			t += int(c)
		}
	}
	return t
}

func main() {
	fmt.Println(f([]string{"ab", "cde"}), g(1))
}

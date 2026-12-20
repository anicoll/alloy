package main

import "fmt"

func f(ms []string) int {
	cap := 7
	t := 0
	for _, m := range ms {
		buf := make([]byte, len(m))
		copy(buf, m)
		for _, c := range buf {
			t += int(c) + cap
		}
	}
	return t
}

func main() { fmt.Println(f([]string{"ab", "c"})) }

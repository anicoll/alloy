package main

import "fmt"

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

func other() int {
	len := func(s string) int { return 99 }
	return len("x")
}

func main() {
	fmt.Println(f([]string{"ab", "cde"}), other())
}

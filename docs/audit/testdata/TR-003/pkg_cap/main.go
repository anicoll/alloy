package main

import "fmt"

// A package-level function may legally shadow the predeclared cap.
func cap(b []byte) int { return 1 << 20 }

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

func main() { fmt.Println(f([]string{"a", "bcdef"})) }

package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func total(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

//go:noinline
func isNil(b []byte) bool { return b == nil }

func cohort(n int, rounds int) int {
	sum := 0
	for r := 0; r < rounds; r++ {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte(r))
		fill(b, byte(r+1))
		sum += total(a) + total(b)
		if isNil(a) {
			sum += 1000
		}
		if b == nil {
			sum += 100000
		}
	}
	return sum
}

func main() { fmt.Println(cohort(0, 3), cohort(4, 3)) }

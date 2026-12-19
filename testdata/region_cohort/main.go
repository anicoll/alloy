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

// cohort: three pointer-free buffers share one iteration.
func cohort(n int, rounds int) int {
	sum := 0
	for r := 0; r < rounds; r++ {
		a := make([]byte, n)
		b := make([]byte, n+1)
		c := make([]byte, 8)
		fill(a, byte(r))
		fill(b, byte(r+1))
		fill(c, byte(r+2))
		sum += total(a) + total(b) + total(c)
	}
	return sum
}

var kept []byte

// leaky: one of the buffers escapes, so the pair is not a cohort.
func leaky(n int, rounds int) int {
	sum := 0
	for r := 0; r < rounds; r++ {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, 1)
		kept = b
		sum += total(a)
	}
	return sum
}

func main() { fmt.Println(cohort(4, 3), leaky(4, 3)) }

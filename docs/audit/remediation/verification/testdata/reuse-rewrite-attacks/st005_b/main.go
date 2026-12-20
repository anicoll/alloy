package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

//go:noinline
func isNil(b []byte) bool { return b == nil }

func cohort(ns []int) int {
	t := 0
	for r, n := range ns {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte(r+1))
		fill(b, byte(r+2))
		c := append([]byte(nil), a...)
		if isNil(a) { t += 1 }
		if isNil(b) { t += 10 }
		if isNil(c) { t += 100 }
		if a[:0] == nil { t += 1000 }
		t += cap(a)*10000 + len(b)*100000 + len(string(a))
		if a != nil { t += 7 }
	}
	return t
}

func main() { fmt.Println(cohort([]int{0, 3, 0, 5, 0}), cohort(nil), cohort([]int{0})) }

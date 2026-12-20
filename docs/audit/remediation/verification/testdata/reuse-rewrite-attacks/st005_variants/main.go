package main

import (
	"encoding/json"
	"fmt"
	"reflect"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

//go:noinline
func isNil(b []byte) bool { return b == nil }

func cohort(ns []int) string {
	out := ""
	for r, n := range ns {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte(r+1))
		fill(b, byte(r+2))
		ja, _ := json.Marshal(a)
		a = append(a, 'x')
		b = append(b[:0], 'y', 'z')
		out += fmt.Sprintf("%d nil=%v/%v cap=%d,%d json=%s ap=%q %q deq=%v\n", n, isNil(a), isNil(b), cap(a), cap(b), ja, a, b, reflect.DeepEqual(a[:0], []byte{}))
	}
	return out
}

func cohortNeg(n int) (s string) {
	defer func() { s = fmt.Sprint(recover()) }()
	for r := 0; r < 2; r++ {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, 1)
		fill(b, 1)
	}
	return "no panic"
}

func main() {
	fmt.Print(cohort([]int{0, 3, 0, 5, 0}))
	fmt.Println(cohortNeg(-1), cohortNeg(0))
	var e []byte
	e = append(e, make([]byte, 0)...)
	fmt.Println(e == nil)
}

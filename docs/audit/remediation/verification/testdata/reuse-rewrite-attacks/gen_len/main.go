package main

import "fmt"

type Num interface{ ~int | ~int8 }

var keep [][]byte

func Fill[N Num](n N, retain bool) {
	for i := 0; i < 3; i++ {
		buf := make([]byte, n)
		buf[0] = byte('a' + i)
		if retain {
			keep = append(keep, buf)
		}
	}
}

type R struct{ x int }

func Gen[T any](n int, ptr func(*T)) {
	for i := 0; i < 3; i++ {
		p, q := new(T), &struct{ v T }{}
		_ = q
		ptr(p)
	}
}

func main() {
	Fill[int8](4, false)
	Fill[int](4, true)
	fmt.Printf("%q\n", keep)
	var saved []*R
	Gen[R](1, func(p *R) { p.x++; saved = append(saved, p) })
	fmt.Println(len(saved), saved[0] == saved[1])
}

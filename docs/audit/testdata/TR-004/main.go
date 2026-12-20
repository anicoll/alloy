package main

import "fmt"

var sink int

func localType(n int) {
	for i := 0; i < n; i++ {
		type Loc struct{ A, B int }
		l := &Loc{A: i}
		l.B = l.A * 2
		sink += l.B
	}
}

func main() { localType(3); fmt.Println(sink) }

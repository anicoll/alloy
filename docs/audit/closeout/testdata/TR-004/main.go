package main

import "fmt"

var sink int

func localType(n int) {
	for i := 0; i < n; i++ {
		type Loc struct {
			A, B int
			P    *int
			Big  [1 << 17]byte // above the compiler's implicit stack limit, so heap allocated
		}
		l := &Loc{A: i}
		l.B = l.A * 2
		l.Big[i] = 1
		sink += l.B
	}
}

func main() { localType(3); fmt.Println(sink) }

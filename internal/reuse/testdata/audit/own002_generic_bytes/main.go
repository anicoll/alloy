package main

import "fmt"

var kept [][]byte

type Benign struct{}

func (Benign) Keep(b []byte) {}

type Retain struct{}

func (Retain) Keep(b []byte) { kept = append(kept, b) }

type Keeper interface{ Keep([]byte) }

func Run[T Keeper](k T, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		buf[0] = byte(i + 1)
		k.Keep(buf)
	}
}

func main() {
	Run(Benign{}, 3)
	Run(Retain{}, 3)
	fmt.Println(kept)
}

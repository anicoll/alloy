package main

import "fmt"

func sum(b []byte) int { s := 0; for i := range b { s += int(b[i]); b[i] = 0xff }; return s }
func run(k uint) {
	for i := 0; i < 2; i++ {
		a := make([]byte, 'a'<<k>>k)
		fmt.Println(sum(a), len(a), cap(a))
	}
}
func main() { run(1); run(40) }

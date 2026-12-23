package main

import "fmt"

func sum(b []byte) (n int) {
	for _, x := range b {
		n += int(x)
	}
	return
}

func run(d []byte) {
	for i := 0; i < 3; i++ {
		d := make([]byte, len(d))
		copy(d, d)
		fmt.Println(sum(d))
		d[0] = 9
	}
}

func main() {
	run(make([]byte, 100000))
}

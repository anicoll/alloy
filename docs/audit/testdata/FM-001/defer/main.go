package main

import "fmt"

var fs []func()

func show(b []byte) { fmt.Println(b[0]) }

func main() {
	for i := 0; i < 3; i++ {
		buf := make([]byte, 4)
		buf[0] = byte(i + 1)
		defer show(buf)
	}
	fmt.Println("end")
}

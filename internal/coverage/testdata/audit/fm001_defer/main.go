package main

import "fmt"

func note(b []byte) { fmt.Print(string(b), " ") }

func run() {
	for i := 0; i < 3; i++ {
		buf := make([]byte, 2)
		buf[0], buf[1] = 'x', '0'+byte(i)
		defer note(buf)
	}
}

func main() { run(); fmt.Println() }

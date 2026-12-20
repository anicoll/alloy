package main

import "os"

func use(b []byte) int { return int(b[0]) }

func f() int {
	b := make([]byte, 8)
	b[0] = 1
	return use(b)
}

func main() {
	go os.Exit(0)
	f()
	select {}
}

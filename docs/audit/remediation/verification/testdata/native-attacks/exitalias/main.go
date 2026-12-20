package main

import (
	o "os"
)

func use(b []byte) int { return int(b[0]) }

func f() int {
	b := make([]byte, 8)
	b[0] = 1
	return use(b)
}

func main() {
	f()
	exit := o.Exit
	exit(0)
}

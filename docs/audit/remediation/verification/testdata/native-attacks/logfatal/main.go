package main

import "log"

func use(b []byte) int { return int(b[0]) }

func f() int {
	b := make([]byte, 8)
	b[0] = 1
	return use(b)
}

func main() {
	if f() > 0 {
		log.Fatal("boom")
	}
}

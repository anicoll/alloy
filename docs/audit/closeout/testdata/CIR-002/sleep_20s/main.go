package main

import "time"

func use(b []byte) int { return int(b[0]) }

func main() {
	b := make([]byte, 8)
	b[0] = 1
	println(use(b))
	time.Sleep(20 * time.Second) // stands in for "forever"; -exec -timeout=3s should cut this at 3s
}

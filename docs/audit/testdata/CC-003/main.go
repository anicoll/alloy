package main

import "time"

func use(p []byte) {
	_ = p[0]
	_ = p[1]
}

func main() {
	b := make([]byte, 64)
	go func() { use(b) }()
	time.Sleep(50 * time.Millisecond)
}

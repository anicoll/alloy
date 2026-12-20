package main

import "time"

var sink int

func sum(p []byte) {
	for i := range p {
		sink += int(p[i])
	}
}

func main() {
	b := make([]byte, 16)
	go func() { sum(b) }()
	time.Sleep(10 * time.Millisecond)
}

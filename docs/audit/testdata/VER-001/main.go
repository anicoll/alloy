package main

var sum int

func read(p []byte) { sum += int(p[0]) }

func main() {
	b := make([]byte, 8)
	b[0] = 3
	read(b)
	if sum != 3 {
		panic("bad")
	}
}

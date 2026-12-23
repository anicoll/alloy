package main

var shared []byte

func main() {
	shared = make([]byte, 8)
	shared[0] = 1
	read()
	count()
}

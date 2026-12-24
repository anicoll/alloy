package main

var shared []byte

func main() {
	shared = make([]byte, 8)
	fill()
	old := shared
	shared = nil
	use(old)
}

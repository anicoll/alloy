package main

func main() {
	b := make([]byte, 128)
	b[0] = 42
	_ = b[0]
}
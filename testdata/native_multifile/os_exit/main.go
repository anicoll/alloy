package main

func main() {
	b := make([]byte, 8)
	c := b
	b[0] = 1
	b = nil
	c[0] = 2
	quit()
}

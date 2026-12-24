package main

func main() {
	b := newBuffer()
	c := b
	b[0] = 1
	b = nil
	use(c)
}

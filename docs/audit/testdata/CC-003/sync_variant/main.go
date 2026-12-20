package main

func use(p []byte) {
	_ = p[0]
	_ = p[1]
}

func main() {
	b := make([]byte, 64)
	_ = b[0]
	use(b)
}

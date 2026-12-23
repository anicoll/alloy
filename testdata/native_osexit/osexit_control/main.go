package main



func use(b []byte) int { return int(b[0]) }

func f() int {
	b := make([]byte, 8)
	b[0] = 1
	x := b
	b = nil // the logical release
	return use(x)
}

func main() {
	println(f())
}

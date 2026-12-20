package main

var sum int

func use(v byte) { sum = sum*31 + int(v) }

func rd(p []byte) { use(p[0]) }

// The deferred call reads b after the last direct access, at return.
func f() {
	b := make([]byte, 8)
	b[0] = 3
	defer rd(b)
	use(b[1])
}

func main() {
	f()
	println(sum)
}

package main

var sink int

func use(b []byte) { sink += int(b[0]) }

func f() {
	b := make([]byte, 8)
	b[0] = 1
	use(b)
}

func g() {
	b := make([]byte, 8)
	use(b)
	b[1] = 2
}

func main() {
	f()
	g()
	println(sink)
}

package main

var total int

func read(p []byte) { total += int(p[0]) }

func f() {
	a, b := make([]byte, 4), make([]byte, 4)
	b[0] = 1
	read(b)
	a[0] = 2
	read(a)
	total += int(a[0])
}

func main() {
	f()
	println(total)
}

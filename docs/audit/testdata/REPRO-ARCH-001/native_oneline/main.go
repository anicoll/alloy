package main

var total int

func read(p []byte) { total += int(p[0]) }

func f() {
	a := make([]byte, 4); b := make([]byte, 4)
	a[0] = 1
	read(a) // a's analyser release is placed before this call (OWN-001)
	b[0] = 2
	total += int(b[0])
}

func main() {
	f()
	println(total)
}

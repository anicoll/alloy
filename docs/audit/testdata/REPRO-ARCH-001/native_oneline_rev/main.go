package main

var total int

func read(p []byte) { total += int(p[0]) }

func f() {
	a := make([]byte, 4); b := make([]byte, 4)
	b[0] = 1
	read(b) // b's release precedes this call (OWN-001); a is fine
	a[0] = 2
	total += int(a[0])
}

func main() {
	f()
	println(total)
}

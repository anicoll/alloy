package main

var total int

func scan(p []byte) {
	total += int(p[0]) + int(p[1]) + int(p[2]) + int(p[3])
}

func main() {
	buf := make([]byte, 4)
	buf[0] = 1
	buf[1] = 2
	buf[2] = 3
	buf[3] = 4
	scan(buf)
	if total != 10 {
		panic("bad")
	}
}

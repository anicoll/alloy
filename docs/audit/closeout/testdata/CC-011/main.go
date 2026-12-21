package main

var sink int

func sum(p []byte) {
	for i := range p {
		sink += int(p[i])
	}
}

func main() {
	b := make([]byte, 16)
	b[0] = 1
	sum(b)
}

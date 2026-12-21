package main

func use(b []byte) int { return int(b[0]) }

func main() {
	b := make([]byte, 8)
	b[0] = 1
	println(use(b))
	for {
	}
}

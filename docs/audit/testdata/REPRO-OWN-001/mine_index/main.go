package main



func sum(b []byte) int {
	s := 0
	for i := 0; i < len(b); i++ { x := b[i]
		s += int(x)
	}
	return s
}

func work() int {
	b := make([]byte, 4)
	b[0] = 1
	b[1] = 2
	b[2] = 3
	b[3] = 4
	return sum(b)
}

func main() {
	println(work())
}

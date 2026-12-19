package main

// Independent instances of one static allocation site must get distinct
// identities, each released on its own.

func main() {
	total := 0
	for i := 0; i < 3; i++ {
		b := make([]byte, 16)
		b[0] = byte(i)
		total += int(b[0])
	}
	println(total)
}

package main

// Identity must flow through var declarations and returned values, and a
// returned buffer must not be released by the function that built it.

func build() []byte {
	b := make([]byte, 32)
	b[0] = 1
	return b
}

func main() {
	var direct = make([]byte, 16)
	direct[0] = 2

	got := build()
	_ = got[0]
}

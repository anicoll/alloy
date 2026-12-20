package main

// The allocation's only accesses end the function, so the analyser's
// release point is the scope end the independent model evaluates.
func main() {
	b := make([]byte, 4)
	b[0] = 1
	_ = b[0]
}

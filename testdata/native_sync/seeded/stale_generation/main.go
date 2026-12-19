package main

// A stale alias of an earlier generation is used after the variable was
// reallocated: the new allocation must not validate the old identity.

func main() {
	buf := make([]byte, 64)
	old := buf
	buf = nil // generation 1 released
	buf = make([]byte, 64)
	_ = buf[0]
	_ = old[0] // stale: refers to generation 1
}

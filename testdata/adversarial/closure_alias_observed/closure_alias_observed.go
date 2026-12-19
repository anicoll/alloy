package main

// Captured closure alias, made observable: the closure captures its own
// reference to the storage and is called after the premature release.

func main() {
	buf := make([]byte, 128)
	keep := buf

	read := func() {
		_ = keep[0]
	}

	buf = nil // premature release; the closure still references the storage
	read()
}

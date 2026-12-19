package main

// Access through an interior pointer after the buffer was released.

func main() {
	buf := make([]byte, 64)
	p := &buf[8]

	buf = nil // premature release; p still points into the storage
	*p = 1
}

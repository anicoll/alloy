package main

// Invalid ownership transfer: the buffer is logically released, then handed
// to a channel receiver through a surviving alias.

func main() {
	owned := make([]byte, 64)
	keep := owned
	ch := make(chan []byte, 1)

	owned = nil // release
	ch <- keep  // transfer of released storage
	<-ch
}

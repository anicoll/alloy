package main

var sink int

//go:noinline
func consume(b []byte) { sink += len(b) }

func main() {
	b := make([]byte, 8)
	consume(b)
	println(sink)
}

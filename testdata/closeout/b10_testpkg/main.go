package main

var sink int

func serve(n int) {
	for i := 0; i < 3; i++ {
		buf := make([]byte, n)
		buf[0] = byte(i)
		sink += int(buf[0])
	}
}

func main() {
	serve(1 << 16)
	println(sink)
}

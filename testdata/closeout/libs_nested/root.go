package libsnested

var Sink int

func consume(b []byte) { Sink += len(b) + int(b[0]) }

func Work(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 100000)
		buf[0] = byte(i)
		consume(buf)
	}
}

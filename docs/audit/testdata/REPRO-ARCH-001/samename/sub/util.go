package sub

var Total int

func read(p []byte) { Total += int(p[0]) }

func Run() {
	b := make([]byte, 4)
	b[0] = 1
	read(b)
}

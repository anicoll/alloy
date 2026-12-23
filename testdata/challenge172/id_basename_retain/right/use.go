package right

var kept []byte

func use(b []byte) int {
	if kept == nil {
		kept = b
	}
	return int(b[0])
}

func finish() int {
	if kept == nil {
		return 0
	}
	return 1000 * int(kept[0])
}

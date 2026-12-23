package one

var kept [][]byte

func Use(b []byte) int {
	kept = append(kept[:0], []byte{b[0]})
	return len(b)
}

func Dump() string { return string(kept[0]) }

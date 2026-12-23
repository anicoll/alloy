package two

var kept [][]byte

func Use(b []byte) int {
	kept = append(kept[:len(kept):len(kept)], b)
	return len(b)
}

func Dump() string { return string(kept[0]) }

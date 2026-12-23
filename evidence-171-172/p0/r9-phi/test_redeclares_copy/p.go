package p

func Fill(src string, n int) (s int) {
	for i := range n {
		b := make([]byte, len(src))
		copy(b, src)
		b[0] = byte(i)
		s += len(b)
	}
	return
}

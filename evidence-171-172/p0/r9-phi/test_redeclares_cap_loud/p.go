package p

func Sum(n int) (s int) {
	for i := range 4 {
		b := make([]byte, n+i)
		b[0] = byte(i)
		for _, c := range b {
			s += int(c)
		}
	}
	return
}

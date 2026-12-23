package right

// Work is byte for byte the same in both packages; only use.go differs.
func Work(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		for j := range b {
			b[j] = byte('a' + i)
		}
		total += use(b)
	}
	return total + finish()
}

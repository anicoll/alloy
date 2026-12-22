package under

// Held is read by the caller after Work.
var Held []byte

// Work fills one buffer per size.
func Work(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		for k := range b {
			total += 1000 * int(b[k])
			b[k] = byte('a' + i)
		}
		if i == 0 {
			Held = b
		}
		total = total*3 + int(b[0]) + len(b)
	}
	return total
}

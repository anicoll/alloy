package plus

// Held is read by the caller after Work.
var Held []byte

// Work fills two buffers per size.
func Work(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		for k := range a {
			total += 1000 * (int(a[k]) + int(b[k]))
			a[k], b[k] = byte('a'+i), byte('n'+i)
		}
		if i == 0 {
			Held = b[1:5]
		}
		total = total*3 + int(a[0]) - int(b[0])
	}
	return total
}

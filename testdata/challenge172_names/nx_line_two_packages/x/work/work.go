// Package work sums.
package work

// Run returns a total.
func Run(sizes []int) (t int) {
	for i, n := range sizes {
//line work.go:9:1
		buf := make([]byte, n)
		fill(buf, byte(i+1))
		t += tally(buf)
	}
	return t
}

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

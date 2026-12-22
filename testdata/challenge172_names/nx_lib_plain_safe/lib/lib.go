// nx_lib_plain_safe: the library calls no code from outside, so an unseen caller changes nothing.
// Analysed: ./nx_lib_plain_safe/lib. Run: ./nx_lib_plain_safe/app.
// Package lib sums.
package lib

// Sum reads each buffer before and after filling it.
func Sum(sizes []int) int {
	t := 0
	for i, n := range sizes {
		buf := make([]byte, n)
		t = t*10 + tally(buf)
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

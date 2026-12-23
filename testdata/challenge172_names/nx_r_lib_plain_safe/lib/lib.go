// nx_r_lib_plain_safe: the library calls nothing from outside, so an unseen caller changes nothing.
// Analysed: ./nx_r_lib_plain_safe/lib. Run: ./nx_r_lib_plain_safe/app.
// Package lib sums pairs.
package lib

// Sum reads both buffers before and after filling them.
func Sum(sizes []int) (t int) {
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		t = t*3 + tally(a) + tally(b)
		fill(a, byte(i+1))
		fill(b, byte(i+2))
		t = t*2 + tally(a) + tally(b)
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

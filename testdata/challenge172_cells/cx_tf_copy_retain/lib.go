// cx_tf_copy_retain: run copies the buffer out with the predeclared copy; the test file
// declares a function copy that keeps its source.
package lib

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

func run(sizes []int) int {
	total := 0
	var out [64]byte
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		total += copy(out[:], b) + int(out[0])
	}
	return total
}

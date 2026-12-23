// Package work has a twin.
package work

// Run returns one row per size.
func Run(sizes []int) (out [][]byte) {
	for i, n := range sizes {
		buf := make([]byte, n)
		fill(buf, byte(i+1))
		out = append(out, []byte(string(buf)))
	}
	return out
}

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

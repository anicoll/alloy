// Package work keeps.
package work

// Run returns every buffer.
func Run(sizes []int) (out [][]byte) {
	for i, n := range sizes {
//line work.go:9:1
		buf := make([]byte, n)
		fill(buf, byte(i+1))
		out = append(out, buf)
	}
	return out
}

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

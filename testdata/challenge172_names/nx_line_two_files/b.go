package main

func keepAll(sizes []int) (out [][]byte) {
	for i, n := range sizes {
//line shared.y:12:1
		buf := make([]byte, n)
		fill(buf, byte(i+1))
		out = append(out, buf)
	}
	return out
}

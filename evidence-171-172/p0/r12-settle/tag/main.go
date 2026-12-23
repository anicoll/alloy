package main

var kept []byte

func f[T any](p []byte, x T, n int) {
	if n == 0 {
		kept = p
		return
	}
	f(p, x, n-1)
}
func size() int { return 3 }
func main() {
	var z struct {
		A int `json: "a"`
	}
	for i := range 3 {
		x := make([]byte, size())
		y := make([]byte, size())
		x[0] = byte(i)
		println(x[0])
		f(y, z, 3)
	}
	println(len(kept))
}

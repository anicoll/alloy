// calls_mutualrec_retain: mutual recursion with swapped arguments keeps the
// one that arrives in x.
package main

import "fmt"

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

var kept []byte

// ping and pong swap their arguments on every call, so the buffer that ends
// in x started in either position.
func ping(x, y []byte, d int) int {
	if d == 0 {
		if kept == nil {
			kept = x
		}
		return tally(x) + len(y)
	}
	return pong(y, x, d-1)
}

func pong(x, y []byte, d int) int { return ping(x, y, d) }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += ping([]byte("other"), b, 5)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	fmt.Println(string(kept))
}

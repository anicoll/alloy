// Correct program: paths that leave before the proposed release point.
package main

var sink byte

func f(n int) int {
	b := make([]byte, 8)
	b[0] = 1
	if n == 0 {
		return 0
	}
	sink = b[0]
	n++
	return n
}

func loop(sizes []int) {
	for _, n := range sizes {
		buf := make([]byte, n)
		buf[0] = byte(n)
		if n > 40 {
			continue
		}
		sink += buf[0]
	}
}

func main() {
	f(0)
	f(1)
	loop([]int{32, 64, 16, 48})
}

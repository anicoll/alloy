// yx_b_twoinstances_safe: only a byte of each buffer leaves the inner loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func pairUp(round int) int {
	var two [2]byte
	for j := range two {
		b := make([]byte, 3)
		fill(b, byte('a'+round+7*j))
		two[j] = b[1]
	}
	return int(two[0])*1000 + int(two[1])
}

func main() {
	for r := range 3 {
		fmt.Println(pairUp(r))
	}
}

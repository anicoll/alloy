// yx_b_reentered_retain: buffers of the middle level outlive their round, and each is alive while the level below runs the same loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func walk(depth int, out *[][]byte) int {
	t := 0
	for i := range 2 {
		b := make([]byte, 4)
		fill(b, byte('a'+8*depth+2*i))
		if depth > 0 {
			t += walk(depth-1, out)
		}
		t += int(b[3])
		if depth == 1 {
			*out = append(*out, b)
		}
	}
	return t
}

func main() {
	var out [][]byte
	fmt.Println(walk(2, &out))
	for _, o := range out {
		fmt.Println(string(o))
	}
}

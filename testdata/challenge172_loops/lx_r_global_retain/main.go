// lx_r_global_retain: the second of three buffers of different sizes is kept
// in a package-level map.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

var bodies = map[int][]byte{}

func main() {
	for i, n := range []int{3, 5, 4} {
		head := make([]byte, 2)
		body := make([]byte, n)
		tail := make([]byte, n+1)
		fill(head, byte(i))
		fill(body, byte('a'+6*i))
		fill(tail, byte(9*i))
		bodies[i] = body
		if head[1]+tail[n] == 0 {
			return
		}
	}
	fmt.Println(string(bodies[0]), string(bodies[1]), string(bodies[2]))
}

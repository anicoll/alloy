// lx_b_selectdefault_retain: the channel has room for one buffer, so the send
// case runs in round 0 and default afterwards.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{4, 4, 4}
	first := make(chan []byte, 1)
	dropped := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+10*i))
		select {
		case first <- b:
		default:
			dropped++
		}
	}
	fmt.Println(dropped, string(<-first))
}

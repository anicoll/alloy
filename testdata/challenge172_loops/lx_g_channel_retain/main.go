// lx_g_channel_retain: a queue of grown buffers is drained after the loop.
package main

import "fmt"

func main() {
	q := make(chan []byte, 3)
	for i := range 3 {
		var buf []byte
		buf = append(buf, byte('a'+i), byte('p'+i))
		q <- buf
	}
	close(q)
	for b := range q {
		fmt.Print(string(b), " ")
	}
	fmt.Println()
}

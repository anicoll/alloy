// lx_r_channel_retain: the frame header is reused for nothing, but the frame
// body waits in a channel.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func main() {
	q := make(chan []byte, 4)
	t := 0
	for i, n := range []int{3, 4, 3} {
		hdr := make([]byte, n-1)
		body := make([]byte, n)
		fill(hdr, byte(i))
		fill(body, byte('a'+7*i))
		t += sum(hdr)
		q <- body
	}
	close(q)
	for b := range q {
		fmt.Print(string(b), " ")
	}
	fmt.Println(t)
}

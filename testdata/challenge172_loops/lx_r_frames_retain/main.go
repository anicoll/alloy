// lx_r_frames_retain: both buffers are fields of a frame that is appended by
// value.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type frame struct{ hdr, body []byte }

func main() {
	var fs []frame
	for i, n := range []int{2, 3, 2} {
		h := make([]byte, 2)
		b := make([]byte, n)
		fill(h, byte('0'+2*i))
		fill(b, byte('a'+3*i))
		fs = append(fs, frame{h, b})
	}
	for _, f := range fs {
		fmt.Print(string(f.hdr), ":", string(f.body), " ")
	}
	fmt.Println()
}

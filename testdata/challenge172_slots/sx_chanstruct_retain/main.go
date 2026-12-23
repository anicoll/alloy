// sx_chanstruct_retain: the container itself is sent by value, so the receiver
// holds the old headers.
package main

import "fmt"

type frame struct {
	plane [2][]byte
}

func (f *frame) Draw(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	f.plane[i] = d
}

func main() {
	f := &frame{}
	frames := make(chan frame, 3)
	for i := 0; i < 3; i++ {
		f.Draw(0, []byte{'f', byte('0' + i)})
		frames <- *f
	}
	close(frames)
	for g := range frames {
		fmt.Print(string(g.plane[0]), " ")
	}
	fmt.Println()
}

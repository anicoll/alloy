// sx_buffered_retain: the old header waits in a buffered channel while the
// slot is replaced.
package main

import "fmt"

type mbox struct {
	out [2][]byte
}

func (m *mbox) Stage(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	m.out[i] = d
}

func main() {
	m := &mbox{}
	ch := make(chan []byte, 2)
	for _, s := range []string{"msg1", "msg2"} {
		m.Stage(0, []byte(s))
		select {
		case ch <- m.out[0]:
		default:
			fmt.Println("full")
		}
	}
	fmt.Println(string(<-ch), string(<-ch))
}

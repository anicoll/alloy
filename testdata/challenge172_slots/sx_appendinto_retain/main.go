// sx_appendinto_retain: append to a shortened old value writes into its
// storage and returns a view of it.
package main

import "fmt"

var msgs [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	msgs[i] = d
}

func main() {
	put(0, []byte("err: timeout"))
	short := append(msgs[0][:5], "eof"...)
	put(0, []byte("ok: finished"))
	fmt.Println(string(short), string(msgs[0]))
}

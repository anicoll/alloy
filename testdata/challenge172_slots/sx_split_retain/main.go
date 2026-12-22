// sx_split_retain: the parts from bytes.Split are views of the old value.
package main

import (
	"bytes"
	"fmt"
)

var csv [1][]byte

func load(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	csv[i] = d
}

func main() {
	load(0, []byte("a,bb,ccc"))
	parts := bytes.Split(csv[0], []byte(","))
	load(0, []byte("d,ee,fff"))
	for _, p := range parts {
		fmt.Print(string(p), " ")
	}
	fmt.Println(string(csv[0]))
}

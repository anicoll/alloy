// sx_closurehold_retain: the getter closes over the old header and is called
// after the put.
package main

import "fmt"

var live [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	live[i] = d
}

func snapshot(i int) func(int) byte {
	b := live[i]
	return func(k int) byte { return b[k] }
}

func main() {
	put(0, []byte("mnop"))
	at := snapshot(0)
	put(0, []byte("1234"))
	fmt.Printf("%c%c %s\n", at(0), at(3), live[0])
}

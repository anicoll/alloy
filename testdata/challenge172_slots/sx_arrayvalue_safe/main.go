// sx_arrayvalue_safe: the conversion to an array value copies the bytes.
package main

import "fmt"

var macs [1][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	macs[i] = d
}

func main() {
	put(0, []byte{1, 2, 3, 4, 5, 6})
	mac := [6]byte(macs[0])
	put(0, []byte{6, 5, 4, 3, 2, 1})
	fmt.Println(mac, macs[0])
}

// Package lib keeps copies in slots.
package lib

var slots [4][]byte

func Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	slots[i] = d
}

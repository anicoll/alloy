// sx_arrayptr_retain: the conversion to an array pointer shares the storage of
// the old value.
package main

import "fmt"

var ids [2][]byte

func setID(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	ids[i] = d
}

func main() {
	setID(0, []byte{1, 2, 3, 4})
	id := (*[4]byte)(ids[0])
	setID(0, []byte{9, 9, 9, 9})
	fmt.Println(*id, ids[0])
}

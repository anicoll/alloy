// sx_trimspace_retain: bytes.TrimSpace returns a part of its argument, here
// the old value.
package main

import (
	"bytes"
	"fmt"
)

type form struct {
	fields [2][]byte
}

func (f *form) Set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	f.fields[i] = d
}

func main() {
	f := &form{}
	f.Set(0, []byte("  name  "))
	name := bytes.TrimSpace(f.fields[0])
	f.Set(0, []byte("xxxxxxxx"))
	fmt.Printf("%q %q\n", name, f.fields[0])
}

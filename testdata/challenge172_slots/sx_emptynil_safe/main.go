// sx_emptynil_safe: an empty value is not nil, an untouched slot is, and cap
// equals len for a make without a capacity.
package main

import "fmt"

type opt struct {
	arg [3][]byte
}

func (o *opt) Set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	o.arg[i] = d
}

func main() {
	o := &opt{}
	fmt.Println(o.arg[0] == nil, o.arg[1] == nil)
	for _, v := range [][]byte{[]byte("long value"), {}, nil, []byte("tiny"), []byte("a much longer value")} {
		o.Set(1, v)
		fmt.Println(o.arg[0] == nil, o.arg[1] == nil, len(o.arg[1]), cap(o.arg[1]))
	}
}

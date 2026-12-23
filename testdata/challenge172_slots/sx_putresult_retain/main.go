// sx_putresult_retain: the put returns the stored value; the first result is
// read after the second put.
package main

import "fmt"

type pool struct {
	last [1][]byte
}

func (p *pool) Intern(v []byte) []byte {
	d := make([]byte, len(v))
	copy(d, v)
	p.last[0] = d
	return d
}

func main() {
	p := &pool{}
	a := p.Intern([]byte("left"))
	b := p.Intern([]byte("rite"))
	fmt.Println(string(a), string(b))
}

// sx_deferarg_retain: the arguments of a deferred call are evaluated at the
// defer statement, so show holds the old header until after the put.
package main

import "fmt"

type page struct {
	rows [2][]byte
}

func (p *page) write(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	p.rows[i] = d
}

func show(b []byte) { fmt.Println("deferred", string(b)) }

func (p *page) flip() {
	defer show(p.rows[0])
	p.write(0, []byte("right"))
	fmt.Println("now", string(p.rows[0]))
}

func main() {
	p := &page{}
	p.write(0, []byte("lefts"))
	p.flip()
}

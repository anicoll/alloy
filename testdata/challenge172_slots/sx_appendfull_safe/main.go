// sx_appendfull_safe: a slot value has no spare capacity, also after a shorter
// put, so append must copy it.
package main

import "fmt"

type path struct {
	dir [2][]byte
}

func (p *path) Set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	p.dir[i] = d
}

func main() {
	p := &path{}
	p.Set(0, []byte("/usr/local"))
	p.Set(0, []byte("/usr"))
	full := append(p.dir[0], "/bin"...)
	p.Set(0, []byte("/opt"))
	fmt.Println(string(full), string(p.dir[0]))
}

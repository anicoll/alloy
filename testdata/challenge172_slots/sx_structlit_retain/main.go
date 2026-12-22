// sx_structlit_retain: the event keeps the old header next to the new one.
package main

import "fmt"

type prop struct {
	val [2][]byte
}

func (p *prop) assign(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	p.val[i] = d
}

type event struct{ old, new []byte }

func (p *prop) Update(i int, v string) event {
	e := event{old: p.val[i]}
	p.assign(i, []byte(v))
	e.new = p.val[i]
	return e
}

func main() {
	p := &prop{}
	p.Update(0, "off")
	e := p.Update(0, "on")
	fmt.Printf("%s -> %s\n", e.old, e.new)
}

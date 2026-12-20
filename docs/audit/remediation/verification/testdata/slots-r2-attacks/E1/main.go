package main

import "fmt"

type Inner struct{ slots [4][]byte }
type Mid struct{ *Inner }
type Outer struct {
	x int
	*Mid
}

func (c *Outer) Put(i int, in []byte) (err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("%v", e)
		}
	}()
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
	return nil
}
func (c *Outer) Get(i int) string { return string(c.slots[i]) }

func main() {
	for _, o := range []*Outer{nil, {}, {Mid: &Mid{}}, {Mid: &Mid{&Inner{}}}} {
		fmt.Println(o.Put(0, []byte("abc")))
		if o != nil && o.Mid != nil && o.Inner != nil {
			fmt.Println(o.Put(0, []byte("xyz")), o.Get(0))
		}
	}
}

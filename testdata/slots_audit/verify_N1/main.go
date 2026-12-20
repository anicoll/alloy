package main

import "fmt"

type Inner struct{ slots [4][]byte }
type Outer struct{ *Inner }

var noted int

func note(n int) { noted += n }

func (c *Outer) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	note(len(d))
	c.slots[i] = d
}
func (c *Outer) Text(i int) string { return string(c.slots[i]) }

func main() {
	c := &Outer{}
	func() {
		defer func() { fmt.Println("recovered:", recover() != nil) }()
		c.Put(0, []byte("q"))
	}()
	c2 := &Outer{&Inner{}}
	c2.Put(0, []byte("abc"))
	fmt.Println(c2.Text(0), "noted", noted)
}

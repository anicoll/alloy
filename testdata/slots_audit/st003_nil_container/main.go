package main

import "fmt"

type C2 struct{ slots [4][]byte }

var noted int
func note(n int) { noted += n }

func (c *C2) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	note(len(d))
	c.slots[i] = d
}
func (c *C2) Text(i int) string { return string(c.slots[i]) }

func main() {
	var c2 *C2
	func() {
		defer func() { fmt.Println("recovered:", recover() != nil) }()
		c2.Put(0, []byte("q"))
	}()
	var c3 C2
	c3.Put(0, []byte("abc"))
	func() {
		defer func() { fmt.Println("recovered:", recover() != nil) }()
		c3.Put(7, []byte("q"))
	}()
	fmt.Println(c3.Text(0), "noted", noted)
}

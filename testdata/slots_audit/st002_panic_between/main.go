package main

import "fmt"

type Cache struct{ slots [4][]byte }

func fill(d []byte, n int) {
	for i := 0; i < n; i++ {
		d[i] = 'Z' // panics once i reaches len(d)
	}
}

func (c *Cache) Put(i int, in []byte, n int) {
	d := make([]byte, len(in))
	copy(d, in)
	fill(d, n)
	c.slots[i] = d
}
func (c *Cache) Text(i int) string { return string(c.slots[i]) }

func try(c *Cache, i int, in string, n int) {
	defer func() { fmt.Println("recovered:", recover() != nil) }()
	c.Put(i, []byte(in), n)
}

func logd(d []byte) { fmt.Println("logging", len(d)) }

type C2 struct{ slots [4][]byte }

func (c *C2) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	logd(d)
	c.slots[i] = d
}
func (c *C2) Text(i int) string { return string(c.slots[i]) }

func main() {
	var c Cache
	c.Put(0, []byte("abcd"), 0)
	try(&c, 0, "wxyz", 9) // panics inside fill after zeroing/overwriting
	fmt.Println(c.Text(0))

	var c2 *C2
	func() {
		defer func() { fmt.Println("recovered:", recover() != nil) }()
		c2.Put(0, []byte("q"))
	}()
	var c3 C2
	func() {
		defer func() { fmt.Println("recovered:", recover() != nil) }()
		c3.Put(7, []byte("q"))
	}()
}

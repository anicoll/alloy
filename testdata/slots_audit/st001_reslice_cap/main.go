package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Ext(i, n int) (r string) {
	defer func() {
		if e := recover(); e != nil {
			r = fmt.Sprint("panic: ", e)
		}
	}()
	s := c.slots[i]
	return string(s[:len(s)+n])
}
func (c *A) Ext2(i, n int) (r string) {
	defer func() {
		if e := recover(); e != nil {
			r = fmt.Sprint("panic: ", e)
		}
	}()
	return string(c.slots[i][:len(c.slots[i])+n])
}
func main() {
	var a A
	a.Put(0, []byte("abcdefgh"))
	a.Put(0, []byte("xy"))
	fmt.Println(a.Ext(0, 0))
	fmt.Println(a.Ext(0, 2))
	fmt.Println(a.Ext2(0, 2))
}

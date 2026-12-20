package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte, k int) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("rejected")
		}
	}()
	s := in[k:]
	d := make([]byte, len(in))
	copy(d, s)
	c.slots[i] = d
	return nil
}
func (c *A) Get(i int) string { return string(c.slots[i]) }

func main() {
	var a A
	fmt.Println(a.Put(0, []byte("abcdef"), 0))
	fmt.Println(a.Put(0, []byte("ghijkl"), 9))
	fmt.Printf("%q\n", a.Get(0))
	fmt.Println(a.Put(0, []byte("mnopqr"), 2))
	fmt.Printf("%q\n", a.Get(0))
}

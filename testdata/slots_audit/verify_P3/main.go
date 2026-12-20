package main

import "fmt"

type Cache struct{ ents [2][]byte }

var n int
var a, b any = []int{1}, []int{2}
func fill(d []byte) {
	
	n++
	if n < 2 { return }; copy(d, "QQQQQQ")
	_ = a == b
}

func (c *Cache) Put(i int, src []byte) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("rejected")
		}
	}()
	e := make([]byte, len(src))
	copy(e, src)
	fill(e)
	c.ents[i] = e
	return nil
}

func main() {
	var c Cache
	fmt.Println(c.Put(0, []byte("ABCDEF")))
	fmt.Println(string(c.ents[0]))
	fmt.Println(c.Put(0, []byte("xyzuvw")))
	fmt.Println(string(c.ents[0]))
}


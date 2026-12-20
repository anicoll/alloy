package main

import "fmt"

type Cache struct{ ents [2][]byte }

// validate rejects an entry whose first byte is '!'; it also normalises in place.
func validate(b []byte) {
	for i := range b {
		b[i] |= 0x20 // lower-case in place
	}
	if b[0] == '!'|0x20 {
		panic("bad entry")
	}
}

func (c *Cache) Put(i int, src []byte) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("rejected")
		}
	}()
	e := make([]byte, len(src))
	copy(e, src)
	validate(e) // may panic before the store
	c.ents[i] = e
	return nil
}

func main() {
	var c Cache
	fmt.Println(c.Put(0, []byte("ABCDEF")))
	fmt.Println(string(c.ents[0]))
	fmt.Println(c.Put(0, []byte("!XY"))) // rejected: the old entry must survive unchanged
	fmt.Println(string(c.ents[0]))
}

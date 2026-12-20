package main
import ("fmt"; "unsafe")

type Cache struct{ slots [4][]byte }
func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func main() {
	c := &Cache{}
	c.Put(0, []byte("aaaa"))
	h := *(*[]byte)(unsafe.Pointer(&c.slots[0]))
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(h))
}

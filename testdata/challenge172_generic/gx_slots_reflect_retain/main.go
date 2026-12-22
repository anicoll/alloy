// gx_slots_reflect_retain: the reader is called only through reflection.
package main

import (
	"fmt"
	"reflect"
)

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheReflect struct{ slots [4][]byte }

func (c *cacheReflect) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheReflect) Sum(i int) int { return tally(c.slots[i]) }

func (c *cacheReflect) Get(i int) []byte { return c.slots[i] }

func main() {
	c := &cacheReflect{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	get := reflect.ValueOf(c).MethodByName("Get")
	old := get.Call([]reflect.Value{reflect.ValueOf(0)})[0].Bytes()
	c.Put(0, []byte("second"))
	fmt.Println(string(old), c.Sum(0))
}

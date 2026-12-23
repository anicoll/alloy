// sx_once_retain: the function given to sync.Once.Do puts between the read of
// the header and its use.
package main

import (
	"fmt"
	"sync"
)

type config struct {
	vals [2][]byte
}

func (c *config) set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.vals[i] = d
}

var once sync.Once

func (c *config) name() string {
	v := c.vals[1]
	once.Do(func() { c.set(1, []byte("loaded")) })
	return string(v)
}

func main() {
	c := &config{}
	c.set(1, []byte("preset"))
	fmt.Println(c.name(), c.name())
}

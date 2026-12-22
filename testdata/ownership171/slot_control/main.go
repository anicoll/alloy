// Command slot_control is the positive control: its store must be rewritten,
// with every importer and test file loaded, and must print what
// stock prints except that a put no longer allocates.
package main

import (
	"fmt"
	"runtime"

	"example.com/slot_control/lib"
)

func main() {
	c := lib.New()
	var out []byte
	total := 0
	for r := range 50 {
		c.Put(r%4, []byte("0123456789"[:10-r%7]))
		total += c.Sum(r % 4)
		out = c.CopyOut(out[:0], r%4)
	}
	fmt.Println(total, string(out))

	v := make([]byte, 64)
	c.Put(0, v)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range 1000 {
		c.Put(0, v)
	}
	runtime.ReadMemStats(&after)
	fmt.Println("a put allocates:", after.Mallocs-before.Mallocs >= 1000)
}

// lx_t_deferclose_retain: the deferred method calls hold one record each until
// the function returns.
package main

import "fmt"

type file struct {
	name string
	pos  int
}

func (f *file) close() { fmt.Println("close", f.name, f.pos) }

func work(names []string) {
	for i, n := range names {
		f := &file{name: n}
		defer f.close()
		f.pos = 10 * (i + 1)
	}
}

func main() { work([]string{"a", "b", "c"}) }

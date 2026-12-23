// lx_g_methodvalue_retain: the method value keeps a copy of a struct that
// holds the buffer.
package main

import "fmt"

type line struct{ b []byte }

func (l line) print() { fmt.Println(string(l.b)) }

func main() {
	hooks := map[int]func(){}
	for i := range 3 {
		var buf []byte
		buf = append(buf, "row "...)
		buf = append(buf, byte('0'+i))
		hooks[i] = line{buf}.print
	}
	hooks[0]()
	hooks[1]()
	hooks[2]()
}

// lx_t_boxedslice_retain: the slice is boxed in an any list and read back by a
// type switch.
package main

import "fmt"

type rec struct{ name string }

func main() {
	var log []any
	for i, n := range []int{1, 2, 1} {
		items := make([]rec, n)
		items[0].name = fmt.Sprint("n", i)
		log = append(log, i, items)
	}
	for _, v := range log {
		switch x := v.(type) {
		case []rec:
			fmt.Println(len(x), x[0].name)
		}
	}
}

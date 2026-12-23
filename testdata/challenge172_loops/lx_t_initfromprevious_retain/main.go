// lx_t_initfromprevious_retain: each literal reads the record made in the
// round before and then links to it.
package main

import "fmt"

type version struct {
	text string
	prev *version
}

func main() {
	var cur *version
	for _, w := range []string{"a", "b", "c"} {
		v := &version{text: w, prev: cur}
		cur = v
	}
	s := ""
	for v, k := cur, 0; v != nil && k < 5; v, k = v.prev, k+1 {
		s += v.text
	}
	fmt.Println(s)
}

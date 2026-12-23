// lx_t_samelineright_retain: two records are made on one line and only the
// right one is kept.
package main

import "fmt"

type leaf struct {
	name string
	n    int
}

func main() {
	var kept []*leaf
	t := 0
	for i, w := range []string{"a", "b", "c"} {
		l, r := &leaf{w, i}, &leaf{w + w, -i}
		t += l.n
		kept = append(kept, r)
	}
	for _, k := range kept {
		fmt.Print(k.name, k.n, " ")
	}
	fmt.Println(t)
}

// Command typed_key_callee: a callee keeps each record only as a map key (OWN-004,
// -typed).
package main

import "fmt"

type rec struct {
	n    int
	next *rec
}

var seen = map[*rec]int{}

func remember(p *rec, i int) { seen[p] = i }
func main() {
	for i := 0; i < 3; i++ {
		p := &rec{}
		p.n = i
		remember(p, i)
	}
	fmt.Println(len(seen))
}

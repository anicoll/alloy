// Command typed_key_field: a callee keeps the address of a record field only as a map key
// (OWN-004, -typed).
package main

import "fmt"

type rec struct {
	n    int
	next *rec
}

var seen = map[*int]int{}

func remember(p *rec, i int) { seen[&p.n] = i }
func main() {
	for i := 0; i < 3; i++ {
		p := &rec{}
		p.n = i
		remember(p, i)
	}
	fmt.Println(len(seen))
}

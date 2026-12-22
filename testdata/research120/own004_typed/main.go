// Command own004_typed: each iteration's record is used as a map key, so
// three distinct records must stay distinct (OWN-004). Stock output is "3".
package main

import "fmt"

type rec struct {
	n    int
	next *rec
}

var seen = map[*rec]int{}

func run() {
	for i := 0; i < 3; i++ {
		p := &rec{}
		p.n = i
		seen[p] = i
	}
}

func main() {
	run()
	fmt.Println(len(seen))
}

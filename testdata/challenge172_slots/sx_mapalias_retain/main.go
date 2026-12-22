// sx_mapalias_retain: two map keys lead to the same container; the put through
// one of them replaces what was read through the other.
package main

import "fmt"

type zone struct {
	recs [2][]byte
}

func (z *zone) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	z.recs[i] = d
}

func main() {
	z := &zone{}
	zones := map[string]*zone{"north": z, "n": z}
	zones["north"].Put(0, []byte("snow"))
	seen := zones["north"].recs[0]
	zones["n"].Put(0, []byte("rain"))
	fmt.Println(string(seen), string(zones["north"].recs[0]))
}

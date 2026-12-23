// sx_mapvalue_retain: a map element holding the struct by value is copied out;
// the put into the copy must not change the map element.
package main

import "fmt"

type card struct {
	sides [2][]byte
}

func (c *card) Write(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.sides[i] = d
}

func main() {
	var proto card
	proto.Write(0, []byte("front"))
	cards := map[int]card{7: proto}
	work := cards[7]
	work.Write(0, []byte("fresh"))
	fmt.Println(string(work.sides[0]), string(cards[7].sides[0]))
}

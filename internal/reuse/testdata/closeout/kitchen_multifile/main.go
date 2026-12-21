package main

import "fmt"

func main() {
	msgs := []string{"alpha", "be", "gamma", "d", "epsilon", "zeta", "eta", "theta", "iota"}
	var c Cache
	n := Bytes(msgs) + Typed(msgs)
	for r, m := range msgs {
		c.Put(r%4, []byte(m))
		n += c.Sum(r % 4)
	}
	fmt.Println(n)
}

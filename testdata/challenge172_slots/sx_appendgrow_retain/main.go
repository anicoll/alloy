// sx_appendgrow_retain: append past capacity copies the containers, so the old
// and the new slice of them share the slot values.
package main

import "fmt"

type shard struct {
	kv [2][]byte
}

func (s *shard) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	s.kv[i] = d
}

func main() {
	small := make([]shard, 1)
	small[0].Put(1, []byte("before"))
	big := append(small, shard{})
	big[0].Put(1, []byte("after!"))
	fmt.Println(string(small[0].kv[1]), string(big[0].kv[1]))
}

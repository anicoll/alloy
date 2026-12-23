package main

import "fmt"

type cache struct{ slots [2][]byte }
type shard struct {
	c    *cache
	hits int
}

type table struct{ shards []shard }

// rotate: replace the shard set, then store into the current one
func (s *shard) install(dst, src []shard, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	copy(dst, src)
	s.c.slots[0] = d
}

func main() {
	old, neu := &cache{}, &cache{}
	t := &table{shards: []shard{{c: old}}}
	s := &t.shards[0]
	s.install(nil, nil, []byte("aaaa"))
	s.install(t.shards, []shard{{c: neu}}, []byte("bbbb"))
	fmt.Println(string(old.slots[0]), string(neu.slots[0]))
}

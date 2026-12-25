package main

import (
	"fmt"
	"strconv"
)

type slot struct {
	key        string
	value      int
	prev, next int
}

type cache struct {
	slots            []slot
	index            map[string]int
	room, head, tail int
}

func (c *cache) unlink(i int) {
	p, n := c.slots[i].prev, c.slots[i].next
	if p >= 0 {
		c.slots[p].next = n
	} else {
		c.head = n
	}
	if n >= 0 {
		c.slots[n].prev = p
	} else {
		c.tail = p
	}
}

func (c *cache) toFront(i int) {
	c.slots[i].prev = -1
	c.slots[i].next = c.head
	if c.head >= 0 {
		c.slots[c.head].prev = i
	} else {
		c.tail = i
	}
	c.head = i
}

func (c *cache) get(key string) (int, bool) {
	i, ok := c.index[key]
	if !ok {
		return 0, false
	}
	if i != c.head {
		c.unlink(i)
		c.toFront(i)
	}
	return c.slots[i].value, true
}

func (c *cache) put(key string, value int) {
	if i, ok := c.index[key]; ok {
		c.slots[i].value = value
		c.unlink(i)
		c.toFront(i)
		return
	}
	i := len(c.slots)
	if i < c.room {
		c.slots = append(c.slots, slot{key, value, -1, -1})
	} else {
		i = c.tail
		c.unlink(i)
		delete(c.index, c.slots[i].key)
		c.slots[i].key = key
		c.slots[i].value = value
	}
	c.index[key] = i
	c.toFront(i)
}

func main() {
	c := cache{index: map[string]int{}, room: 10000, head: -1, tail: -1}
	hits, sum, x := 0, 0, 99
	for i := 0; i < 3000000; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		r := x >> 9
		k := r % 40000
		if r&3 != 0 {
			k = r % 5000
		}
		key := "user:" + strconv.Itoa(k)
		if v, ok := c.get(key); ok {
			hits++
			sum += v
		} else {
			c.put(key, i)
		}
	}
	fmt.Println(hits, sum)
}

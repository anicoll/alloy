// Command reclamation128 holds one allocation per ownership lifetime class
// of issue #128, for the feasibility classification test.
package main

import (
	"fmt"
	"sync"
)

type User struct {
	Name string
	Tags []string
}

type Node struct{ Next *Node }

var (
	keep  [][]byte
	users []*User
	ch    = make(chan []byte, 4)
	index = map[int][]byte{}
	cache struct{ values [4][]byte }
	names [4]*User
	total int
)

func consume(p []byte) {
	for _, c := range p {
		total += int(c)
	}
}

// Function-confined ownership: the buffer never leaves Confined.
func Confined(n int) {
	data := make([]byte, n)
	data[0] = 1
	consume(data)
}

// Returned ownership.
func Create() *User { return &User{Name: "u"} }

// Ownership transfer to a goroutine.
func Transfer(n int, wg *sync.WaitGroup) {
	data := make([]byte, n)
	data[0] = 2
	wg.Add(1)
	go func(p []byte, wg *sync.WaitGroup) {
		defer wg.Done()
		consume(p)
	}(data, wg)
}

// Bounded shared borrowing joined by a WaitGroup.
func Borrow(n int) {
	data := make([]byte, n)
	data[0] = 3
	var wg sync.WaitGroup
	wg.Add(1)
	go func(p []byte, wg *sync.WaitGroup) {
		defer wg.Done()
		consume(p)
	}(data, &wg)
	wg.Wait()
}

// Persistent storage: retained in a package variable.
func Persist(n int) {
	data := make([]byte, n)
	keep = append(keep, data)
}

// A channel hand-off.
func Send(n int) {
	data := make([]byte, n)
	ch <- data
}

// Loop-local temporary buffer.
func Loop(msgs [][]byte) {
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		consume(buf)
	}
}

// Cyclic ownership.
func Cycle() *Node {
	a := &Node{}
	b := &Node{}
	a.Next = b
	b.Next = a
	return a
}

// Persistent storage in a map.
func Insert(n int) {
	data := make([]byte, n)
	index[n] = data
}

// Persistent replacement of a cache slot, pointer-free and not.
func Replace(i, n int) {
	cache.values[i] = make([]byte, n)
}

func ReplaceUser(i int) {
	names[i] = &User{Name: "r"}
}

func main() {
	Insert(8)
	Replace(1, 8)
	ReplaceUser(1)
	Confined(8)
	users = append(users, Create())
	var wg sync.WaitGroup
	Transfer(8, &wg)
	wg.Wait()
	Borrow(8)
	Persist(8)
	Send(8)
	consume(<-ch)
	Loop([][]byte{[]byte("ab"), []byte("cd")})
	_ = Cycle()
	fmt.Println(total, len(keep), len(users))
}

// sx_copybuiltin_retain: the builtin copy over a slice of containers
// duplicates their slot headers.
package main

import "fmt"

type lane struct {
	q [1][]byte
}

func (l *lane) Push(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	l.q[i] = d
}

func main() {
	lanes := []lane{{}, {}}
	lanes[0].Push(0, []byte("bus"))
	lanes[1].Push(0, []byte("car"))
	saved := make([]lane, len(lanes))
	copy(saved, lanes)
	for i := range lanes {
		lanes[i].Push(0, []byte("..."))
	}
	for i := range saved {
		fmt.Println(string(saved[i].q[0]), string(lanes[i].q[0]))
	}
}

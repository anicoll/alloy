// lx_t_channel_retain: pointers wait in a buffered channel until the loop has
// ended.
package main

import "fmt"

type job struct {
	name string
	cost int
}

func main() {
	q := make(chan *job, 4)
	for i, w := range []string{"cut", "sew", "dye"} {
		j := &job{w, i * 10}
		q <- j
	}
	close(q)
	for j := range q {
		fmt.Println(j.name, j.cost)
	}
}

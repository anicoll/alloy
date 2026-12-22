// cf_release_branch: a goroutine is the last user of a buffer, on one branch only.
package main

import "fmt"

func finish(b []byte, read bool, done chan<- int) {
	n := 0
	if read {
		n = int(b[len(b)-1])
	}
	done <- n
}

func main() {
	done := make(chan int)
	b := make([]byte, 24)
	b[0], b[23] = 3, 5
	go finish(b, true, done)
	fmt.Println(<-done)
	c := make([]byte, 24)
	c[0], c[23] = 3, 7
	go finish(c, false, done)
	fmt.Println(<-done)
}

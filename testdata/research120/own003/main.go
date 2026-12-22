// Command own003: the terminal reads the buffer on one branch and both
// branches join at one return (OWN-003).
package main

import "fmt"

func consume(b []byte, read bool, done chan int) {
	n := 0
	if read {
		n = int(b[0])
	}
	done <- n
}

func main() {
	done := make(chan int)
	b := make([]byte, 16)
	b[0] = 1
	go consume(b, true, done)
	fmt.Println(<-done)
}

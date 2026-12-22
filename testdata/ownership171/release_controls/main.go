// Command release_controls holds one program part per function. In each one
// every path that returns passes exactly one release (F120-4, #171).
package main

import (
	"fmt"
	"os"
	"sync"
)

// straight: one block.
func straight(out chan int) {
	b := make([]byte, 16)
	b[0] = 1
	go straightRead(b, out)
}

func straightRead(b []byte, out chan int) { out <- int(b[0]) }

// ownReturns: every branch reads and has its own return.
func ownReturns(mode int, out chan int) {
	b := make([]byte, 16)
	b[0] = 2
	go ownReturnsRead(b, mode, out)
}

func ownReturnsRead(b []byte, mode int, out chan int) {
	if mode == 0 {
		out <- int(b[0])
		return
	}
	if mode == 1 {
		out <- 9
		return
	}
	out <- int(b[1])
}

// readBeforeLoop: the only read dominates the loop and both returns.
func readBeforeLoop(limit int, out chan int) {
	b := make([]byte, 16)
	b[0] = 3
	go readBeforeLoopRead(b, limit, out)
}

func readBeforeLoopRead(b []byte, limit int, out chan int) {
	n := int(b[0])
	for i := 0; i < limit; i++ {
		if i == n {
			out <- i
			return
		}
	}
	out <- n
}

// panics: the branch that does not read never returns.
func panics(mode int, out chan int) {
	b := make([]byte, 16)
	b[0] = 4
	go panicsRead(b, mode, out)
}

func panicsRead(b []byte, mode int, out chan int) {
	if mode < 0 {
		panic("mode")
	}
	out <- int(b[0])
}

// exits: os.Exit is an ordinary call in the IR; the read follows it.
func exits(mode int, out chan int) {
	b := make([]byte, 16)
	b[0] = 5
	go exitsRead(b, mode, out)
}

func exitsRead(b []byte, mode int, out chan int) {
	if mode < 0 {
		os.Exit(3)
	}
	out <- int(b[0])
}

// forever: the reader never returns.
func forever(tick, out chan int) {
	b := make([]byte, 16)
	b[0] = 6
	go foreverRead(b, tick, out)
}

func foreverRead(b []byte, tick, out chan int) {
	out <- int(b[0])
	for {
		out <- <-tick
	}
}

// unlocks: the deferred call cannot recover.
func unlocks(mu *sync.Mutex, out chan int) {
	b := make([]byte, 16)
	b[0] = 7
	go unlocksRead(b, mu, out)
}

func unlocksRead(b []byte, mu *sync.Mutex, out chan int) {
	mu.Lock()
	defer mu.Unlock()
	out <- int(b[0])
}

// twoOwners: each buffer goes to one of two callers.
func fresh() []byte {
	b := make([]byte, 16)
	b[0] = 8
	return b
}

func twoOwners(mode int, out chan int) {
	if mode == 0 {
		firstOwner(out)
	} else {
		secondOwner(out)
	}
}

func firstOwner(out chan int)  { out <- int(fresh()[0]) }
func secondOwner(out chan int) { out <- int(fresh()[1]) }

// sharedReader: two functions start one reader, each with its own buffer.
func sharedReader(out chan int) {
	firstStarter(out)
	secondStarter(out)
}

func firstStarter(out chan int) {
	b := fresh3()
	go sharedRead(b, out)
}

func secondStarter(out chan int) {
	b := fresh3()
	go sharedRead(b, out)
}

func sharedRead(b []byte, out chan int) { out <- int(b[0]) }

func fresh3() []byte {
	b := make([]byte, 16)
	b[0] = 10
	return b
}

// recursiveOwner: every activation owns a buffer of its own.
func recursiveOwner(depth int, out chan int) {
	b := fresh2()
	if depth > 0 {
		recursiveOwner(depth-1, out)
	}
	out <- int(b[0])
}

func fresh2() []byte {
	b := make([]byte, 16)
	b[0] = 9
	return b
}

func main() {
	out := make(chan int, 32)
	straight(out)
	for _, mode := range []int{0, 1, 2} {
		ownReturns(mode, out)
	}
	readBeforeLoop(5, out)
	panics(0, out)
	exits(0, out)
	forever(make(chan int), out)
	unlocks(new(sync.Mutex), out)
	twoOwners(0, out)
	twoOwners(1, out)
	sharedReader(out)
	recursiveOwner(1, out)
	sum := 0
	for i := 0; i < 15; i++ {
		sum += <-out
	}
	fmt.Println(sum)
}

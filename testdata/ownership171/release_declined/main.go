// Command release_declined holds one program part per function. In each one a
// release after the last access of every branch, plus one at every return that
// is not covered, ends the same buffer twice on some path (F120-4, #171).
package main

import (
	"fmt"
	"sync"
)

// threeWay: three branches join at one return and two of them read.
func threeWay(mode int, out chan int) {
	b := make([]byte, 16)
	b[0] = 1
	go threeWayRead(b, mode, out)
}

func threeWayRead(b []byte, mode int, out chan int) {
	n := 0
	switch mode {
	case 0:
		n = int(b[0])
	case 1:
		n = int(b[1])
	default:
		n = 7
	}
	out <- n
}

// loopBreak: the read leaves the loop by break, the other exit does not read,
// and both meet at the return.
func loopBreak(limit, at int, out chan int) {
	b := make([]byte, 16)
	b[0] = 2
	go loopBreakRead(b, limit, at, out)
}

func loopBreakRead(b []byte, limit, at int, out chan int) {
	n := 0
	for i := 0; i < limit; i++ {
		if i == at {
			n = int(b[0])
			break
		}
	}
	out <- n
}

// lateReturns: one branch returns by itself, the other two share a return.
func lateReturns(mode int, out chan int) {
	b := make([]byte, 16)
	b[0] = 3
	go lateReturnsRead(b, mode, out)
}

func lateReturnsRead(b []byte, mode int, out chan int) {
	if mode == 0 {
		out <- 0
		return
	}
	n := 1
	if mode == 1 {
		n = int(b[0])
	}
	out <- n
}

// callThenGo: the reader runs twice on one buffer, first as a call.
func callThenGo(out chan int) {
	b := make([]byte, 16)
	b[0] = 4
	callThenGoRead(b, out)
	go callThenGoRead(b, out)
}

func callThenGoRead(b []byte, out chan int) { out <- int(b[0]) }

// closureTwice: one closure value is started twice.
func closureTwice(out chan int) {
	b := make([]byte, 16)
	b[0] = 5
	f := func() { out <- int(b[0]) }
	go f()
	go f()
}

// recursive: every activation ends the buffer, after its call or its read.
func recursive(depth int, out chan int) {
	b := make([]byte, 16)
	b[0] = 6
	go recursiveRead(b, depth, out)
}

func recursiveRead(b []byte, depth int, out chan int) {
	if depth > 0 {
		recursiveRead(b, depth-1, out)
		return
	}
	out <- int(b[0])
}

func fresh() []byte {
	b := make([]byte, 16)
	b[0] = 7
	return b
}

// ownerAndCallee: borrowed reads its own buffer and its caller's, and the
// caller owns the latter until the call has returned. Both owners release.
func ownerAndCallee(out chan int) { borrowed(fresh(), out) }

func borrowed(p []byte, out chan int) {
	q := fresh()
	out <- int(q[0]) + int(p[0])
}

// recovered: the panic comes after the read, and the function still returns.
func recovered(zero int, out chan int) {
	b := make([]byte, 16)
	b[0] = 8
	go recoveredRead(b, zero, out)
}

func recoveredRead(b []byte, zero int, out chan int) {
	defer func() {
		if recover() != nil {
			out <- -1
		}
	}()
	n := int(b[0])
	out <- n / zero
}

func main() {
	out := make(chan int, 32)
	for _, mode := range []int{0, 1, 2} {
		threeWay(mode, out)
		lateReturns(mode, out)
	}
	loopBreak(3, 1, out)
	loopBreak(3, 9, out)
	callThenGo(out)
	closureTwice(out)
	recursive(2, out)
	ownerAndCallee(out)
	recovered(0, out)
	var mu sync.Mutex
	sum := 0
	for i := 0; i < 15; i++ {
		mu.Lock()
		sum += <-out
		mu.Unlock()
	}
	fmt.Println(sum)
}

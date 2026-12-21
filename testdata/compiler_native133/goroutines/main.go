// Fixture for issue #133: goroutine transfer with and without a join.
// Run: go run ./testdata/compiler_native133/goroutines  (deterministic checksum)
package main

import (
	"fmt"
	"sync"
)

func sum(b []byte) int {
	s := 0
	for _, c := range b {
		s += int(c)
	}
	return s
}

// joined: WaitGroup joins the borrower before the next iteration.
func joined(msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			total += sum(buf)
		}()
		wg.Wait()
	}
	return total
}

// signalledOnly: the child signals completion on a channel but is not
// joined; the allocation's last access is in a goroutine the analyser
// cannot prove has finished when the iteration ends.
func signalledOnly(msgs [][]byte) int {
	done := make(chan int, len(msgs))
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		go func() { done <- sum(buf) }()
	}
	total := 0
	for range msgs {
		total += <-done
	}
	return total
}

// channelTransfer: ownership moves over a channel to a receiver that
// reads and signals a scalar back; the sender does not read it again.
func channelTransfer(msgs [][]byte) int {
	ch := make(chan []byte)
	go func() {
		for b := range ch {
			_ = sum(b)
		}
	}()
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		ch <- buf
	}
	close(ch)
	return len(msgs)
}

func main() {
	msgs := [][]byte{[]byte("hello"), []byte("world!"), []byte("aa")}
	fmt.Println(joined(msgs) + signalledOnly(msgs) + channelTransfer(msgs))
}

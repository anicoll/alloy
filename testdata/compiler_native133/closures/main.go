// Fixture for issue #133: closure captures at three retention levels.
// Run: go run ./testdata/compiler_native133/closures  (deterministic checksum)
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

var stored []func() int

// joinedSpawn: the goroutine is joined before the loop continues, so
// the per-iteration buffer is confined to one iteration.
func joinedSpawn(msgs [][]byte) int {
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

// storedClosure: the closure capturing buf is retained in a package
// variable and called after the loop, so buf survives its iteration.
func storedClosure(msgs [][]byte) int {
	stored = nil
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		stored = append(stored, func() int { return sum(buf) })
	}
	total := 0
	for _, f := range stored {
		total += f()
	}
	return total
}

// returnedCell: the captured variable's cell escapes in the returned
// closure; the pointee allocation is made at capture creation.
func returnedCell(n int) func() int {
	x := make([]int, n)
	x[0] = 41
	return func() int { return x[0] + 1 }
}

func main() {
	msgs := [][]byte{[]byte("hello"), []byte("world!"), []byte("aa")}
	fmt.Println(joinedSpawn(msgs) + storedClosure(msgs) + returnedCell(3)())
}

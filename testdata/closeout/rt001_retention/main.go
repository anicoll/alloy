// Command retentioncase is the RT-001 fixture (#121): every case ends a batch
// and goes idle. It prints the live heap and the pointer-scannable heap seen
// then. Each referent is 8 MiB of pointers, so both show a retained one.
package main

import (
	"fmt"
	"runtime"
	"runtime/metrics"
	"strings"
	"time"
)

type Blob struct{ Refs []*int }

type Item struct {
	ID    int
	Child *Blob
}

type Rec struct {
	ID    int
	Child *Blob
}

var sink int

//go:noinline
func blob() *Blob { return &Blob{Refs: make([]*int, 1<<20)} }

//go:noinline
func fill(items []Item) {
	for k := range items {
		items[k] = Item{ID: k, Child: blob()}
	}
}

//go:noinline
func use(items []Item) int {
	t := 0
	for k := range items {
		t += items[k].ID + len(items[k].Child.Refs)
	}
	return t
}

//go:noinline
func set(r *Rec) { r.Child = blob() }

//go:noinline
func read(r *Rec) int { return len(r.Child.Refs) }

func fallThrough(reqs <-chan int, _ <-chan int) {
	for n := range reqs {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
	}
}

func continued(reqs <-chan int, _ <-chan int) {
	for n := range reqs {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
		if n > 0 {
			continue
		}
		sink++
	}
}

func labeledContinue(reqs <-chan int, _ <-chan int) {
outer:
	for n := range reqs {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
		for i := 0; i < n; i++ {
			if i == n-1 {
				continue outer
			}
		}
		sink++
	}
}

func broke(reqs <-chan int, gate <-chan int) {
	n := <-reqs
	for {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
		if sink > 0 {
			break
		}
	}
	<-gate
}

func brokeOuter(reqs <-chan int, gate <-chan int) {
	n := <-reqs
outer:
	for i := 0; i < n; i++ {
		for {
			items := make([]Item, n)
			fill(items)
			sink += use(items)
			if sink > 0 {
				break outer
			}
		}
	}
	<-gate
}

func nested(reqs <-chan int, _ <-chan int) {
	for n := range reqs {
		for {
			items := make([]Item, n)
			fill(items)
			sink += use(items)
			if sink > 0 {
				break
			}
		}
	}
}

//go:noinline
func boom(n int) {
	for i := 0; i < n; i++ {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
		if sink > 0 {
			panic("boom")
		}
	}
}

func panicked(reqs <-chan int, gate <-chan int) {
	n := <-reqs
	func() {
		defer func() { _ = recover() }()
		boom(n)
	}()
	<-gate
}

func record(reqs <-chan int, _ <-chan int) {
	for n := range reqs {
		r := &Rec{ID: n}
		set(r)
		sink += read(r)
	}
}

func recordValue(reqs <-chan int, _ <-chan int) {
	for n := range reqs {
		var r Rec
		r.ID = n
		set(&r)
		sink += read(&r)
		// The type name means something else from here on.
		Rec := n
		if Rec > 0 {
			continue
		}
	}
}

// blocked goes idle in the middle of an iteration. The re-entry proof declines
// a channel operation in a loop body, so it is left alone.
func blocked(reqs <-chan int, gate <-chan int) {
	for n := range reqs {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
		<-gate
	}
}

// waitIdle returns once every other goroutine is parked on a channel receive:
// a fixed sleep measures a serving goroutine that has not got there yet.
func waitIdle() {
	buf := make([]byte, 1<<16)
	for {
		others := strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n")[1:]
		parked := 0
		for _, g := range others {
			head, _, _ := strings.Cut(g, "\n")
			if strings.Contains(head, "[chan receive") {
				parked++
			}
		}
		if len(others) > 0 && parked == len(others) {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// Big is too large for the stack, so the retained record lives on the heap and
// stays reachable unless it is reset when the iteration ends.
type Big struct {
	Child *Blob
	Pad   [20000]int
}

//go:noinline
func setBig(r *Big) { r.Child = blob() }

//go:noinline
func readBig(r *Big) int { return len(r.Child.Refs) }

func recordLarge(reqs <-chan int, _ <-chan int) {
	for range reqs {
		r := &Big{}
		setBig(r)
		sink += readBig(r)
	}
}

// A break leaves the record as it is: only liveness can release it.
func recordBreak(reqs <-chan int, gate <-chan int) {
	n := <-reqs
	for {
		r := &Big{}
		setBig(r)
		sink += readBig(r)
		if sink > 0 {
			break
		}
	}
	sink += n
	<-gate
}

func recordBreakCond(reqs <-chan int, gate <-chan int) {
	n := <-reqs
	for i := 0; i < n; i++ {
		r := &Big{}
		setBig(r)
		sink += readBig(r)
		if sink > 0 {
			break
		}
	}
	<-gate
}

func recordBreakNested(reqs <-chan int, _ <-chan int) {
	for n := range reqs {
		for i := 0; i < n; i++ {
			r := &Big{}
			setBig(r)
			sink += readBig(r)
			if sink > 0 {
				break
			}
		}
	}
}

func brokeCond(reqs <-chan int, gate <-chan int) {
	n := <-reqs
	for i := 0; i < n; i++ {
		items := make([]Item, n)
		fill(items)
		sink += use(items)
		if sink > 0 {
			break
		}
	}
	<-gate
}

func idle(name string) {
	runtime.GC()
	runtime.GC()
	s := []metrics.Sample{{Name: "/gc/scan/heap:bytes"}}
	metrics.Read(s)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Println(name, m.HeapAlloc>>20, s[0].Value.Uint64()>>20)
}

func main() {
	for _, c := range []struct {
		name  string
		serve func(<-chan int, <-chan int)
	}{
		{"fallThrough", fallThrough},
		{"continued", continued},
		{"labeledContinue", labeledContinue},
		{"broke", broke},
		{"brokeOuter", brokeOuter},
		{"nested", nested},
		{"panicked", panicked},
		{"record", record},
		{"recordValue", recordValue},
		{"recordLarge", recordLarge},
		{"recordBreak", recordBreak},
		{"recordBreakCond", recordBreakCond},
		{"recordBreakNested", recordBreakNested},
		{"brokeCond", brokeCond},
		{"blocked", blocked},
	} {
		reqs, gate := make(chan int), make(chan int)
		done := make(chan bool)
		go func() {
			c.serve(reqs, gate)
			done <- true
		}()
		reqs <- 4
		waitIdle()
		idle(c.name)
		close(reqs)
		close(gate)
		<-done
	}
}

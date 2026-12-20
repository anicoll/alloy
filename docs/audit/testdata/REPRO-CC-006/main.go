// Command REPRO-CC-006 scripts the tracker events that internal/nativetransform
// emits for RWMutex operations (RUnlock => SyncRelease(&mu), RLock => SyncAcquire(&mu),
// transform.go:1586-1594) and judges them against the Go memory model.
//
//	GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-CC-006
//
// No sleeps: actors are sequenced by an out-of-band channel the tracker never sees.
package main

import (
	"fmt"
	"os"

	ns "github.com/anicoll/alloy/pkg/nativeshadow"
)

type actor struct {
	in  chan func()
	out chan struct{}
}

func newActor() *actor {
	a := &actor{in: make(chan func()), out: make(chan struct{})}
	go func() {
		for f := range a.in {
			f()
			a.out <- struct{}{}
		}
	}()
	return a
}
func (a *actor) do(f func()) { a.in <- f; <-a.out }

func run(name string, want bool, script func(tr *ns.Tracker, mu any, main, g *actor, d int)) bool {
	tr := ns.NewTracker()
	main, g := newActor(), newActor()
	mu := new(int) // identity of the RWMutex
	var d int
	var tok any
	main.do(func() { d = tr.Alloc("data", "data.go:1").ID; tok = tr.GoSpawn() })
	g.do(func() { tr.GoStart(tok) })
	script(tr, mu, main, g, d)
	got := false
	for _, v := range tr.Violations() {
		if v.Code == "unsynchronized_release" {
			got = true
		}
	}
	verdict := "AGREES   "
	if got != want {
		verdict = "MISMATCH "
	}
	fmt.Printf("%s%-58s Go-memory-model verdict: violation=%-5v tracker reported=%v\n", verdict, name, want, got)
	return got == want
}

func main() {
	ok := true
	// Reader goroutine: RLock; read; RUnlock.  main later: RLock; release; RUnlock.
	// RUnlock -> RLock is NOT a happens-before edge in Go. Expect a violation.
	ok = run("W1 reader RUnlock then reader RLock (CC-006)", true,
		func(tr *ns.Tracker, mu any, m, g *actor, d int) {
			g.do(func() { tr.SyncAcquire(mu, "RLock") }) // the transform emits Acquire for RLock
			g.do(func() { tr.Load(d, "read under RLock") })
			g.do(func() { tr.SyncRelease(mu, "RUnlock") }) // ... and Release for RUnlock
			m.do(func() { tr.SyncAcquire(mu, "RLock") })
			m.do(func() { tr.Release(d, "release under RLock") })
		}) && ok
	// Control: writer Unlock -> reader RLock IS an edge. Expect no violation.
	ok = run("W2 control: writer Unlock then RLock", false,
		func(tr *ns.Tracker, mu any, m, g *actor, d int) {
			g.do(func() { tr.SyncAcquire(mu, "Lock") })
			g.do(func() { tr.Store(d, "write under Lock") })
			g.do(func() { tr.SyncRelease(mu, "Unlock") })
			m.do(func() { tr.SyncAcquire(mu, "RLock") })
			m.do(func() { tr.Release(d, "release under RLock") })
		}) && ok
	// Control: reader RUnlock then writer Lock IS an edge. Expect no violation.
	ok = run("W3 control: reader RUnlock then Lock", false,
		func(tr *ns.Tracker, mu any, m, g *actor, d int) {
			g.do(func() { tr.SyncAcquire(mu, "RLock") })
			g.do(func() { tr.Load(d, "read under RLock") })
			g.do(func() { tr.SyncRelease(mu, "RUnlock") })
			m.do(func() { tr.SyncAcquire(mu, "Lock") })
			m.do(func() { tr.Release(d, "release under Lock") })
		}) && ok
	if !ok {
		os.Exit(1)
	}
}

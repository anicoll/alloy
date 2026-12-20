// Command REPRO-CC-005 drives pkg/nativeshadow's event API directly, with the
// order of events scripted (no sleeps, no scheduler dependence), and asks what
// the Go memory model says about each scripted history.
//
//	GOMAXPROCS=2 go run ./docs/audit/testdata/REPRO-CC-005
//
// Each actor is a real goroutine (the tracker keys clocks by goroutine id).
// The actors are sequenced by an out-of-band channel the tracker never sees;
// that channel only serialises the *script*, it is not part of the history
// being judged. The history under judgement is the list of tracker calls.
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

func run(name string, want bool, script func(tr *ns.Tracker, m, a, b *actor, objA, objB int)) bool {
	tr := ns.NewTracker()
	m, a, b := newActor(), newActor(), newActor()
	var oa, ob int
	m.do(func() { oa = tr.Alloc("a", "a.go:1").ID; ob = tr.Alloc("b", "b.go:1").ID })
	var ta, tb any
	m.do(func() { ta = tr.GoSpawn(); tb = tr.GoSpawn() })
	a.do(func() { tr.GoStart(ta) })
	b.do(func() { tr.GoStart(tb) })
	script(tr, m, a, b, oa, ob)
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
	fmt.Printf("%s%-62s Go-memory-model verdict: violation=%-5v tracker reported=%v\n", verdict, name, want, got)
	return got == want
}

func main() {
	ok := true
	ch := new(int) // identity of the channel
	// S1: buffered chan cap 2. B sends first, then A sends; main receives ONCE.
	// Go memory model: the receive pairs with B's send only. A's read of a is
	// not ordered before main's release of a.  Expected: violation.
	ok = run("S1 buffered, recv pairs with B (first send); A unordered", true,
		func(tr *ns.Tracker, m, a, b *actor, oa, ob int) {
			a.do(func() { tr.Load(oa, "A reads a") })
			b.do(func() { tr.Load(ob, "B reads b") })
			b.do(func() { tr.SyncRelease(ch, "B send #1") })
			a.do(func() { tr.SyncRelease(ch, "A send #2") })
			m.do(func() { tr.SyncAcquire(ch, "recv #1"); tr.Release(oa, "release a") })
		}) && ok
	// S1c control: A sends first, so recv #1 pairs with A. Expected: no violation.
	ok = run("S1c control: recv pairs with A (first send)", false,
		func(tr *ns.Tracker, m, a, b *actor, oa, ob int) {
			a.do(func() { tr.Load(oa, "A reads a") })
			a.do(func() { tr.SyncRelease(ch, "A send #1") })
			b.do(func() { tr.SyncRelease(ch, "B send #2") })
			m.do(func() { tr.SyncAcquire(ch, "recv #1"); tr.Release(oa, "release a") })
		}) && ok
	// S1d control: A never sends on ch. Expected: violation (tracker gets this right).
	ok = run("S1d control: A sends on its own channel", true,
		func(tr *ns.Tracker, m, a, b *actor, oa, ob int) {
			other := new(int)
			a.do(func() { tr.Load(oa, "A reads a") })
			a.do(func() { tr.SyncRelease(other, "A send") })
			b.do(func() { tr.SyncRelease(ch, "B send") })
			m.do(func() { tr.SyncAcquire(ch, "recv"); tr.Release(oa, "release a") })
		}) && ok
	// S2 unbuffered: A is still blocked inside its send (release stamped BEFORE
	// the send statement completes); B's send rendezvouses with main's receive.
	// A's send never completed, so nothing orders A's read before main's release.
	ok = run("S2 unbuffered: A blocked in send (pre-stamped), recv pairs with B", true,
		func(tr *ns.Tracker, m, a, b *actor, oa, ob int) {
			a.do(func() { tr.Load(oa, "A reads a") })
			a.do(func() { tr.SyncRelease(ch, "A send (instrumented before the send; A stays blocked)") })
			b.do(func() { tr.SyncRelease(ch, "B send") })
			m.do(func() { tr.SyncAcquire(ch, "recv from B"); tr.Release(oa, "release a") })
		}) && ok
	if !ok {
		os.Exit(1)
	}
}

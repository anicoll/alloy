package nativeshadow

import (
	"testing"
)

// actor runs scripted steps on one real goroutine; the sequencing channel is
// invisible to the tracker, so the tracker sees only the scripted history
// (the REPRO-CC-005 / REPRO-CC-006 drivers, as tests).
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

func (a *actor) stop() { close(a.in) }

// scenario spawns main + n children and runs script; it returns whether an
// unsynchronized_release was reported.
func scenario(t *testing.T, n int, script func(tr *Tracker, m *actor, kids []*actor, obj int)) bool {
	t.Helper()
	tr := NewTracker()
	m := newActor()
	defer m.stop()
	kids := make([]*actor, n)
	var obj int
	toks := make([]any, n)
	m.do(func() {
		obj = tr.Alloc("a", "a.go:1").ID
		for i := range toks {
			toks[i] = tr.GoSpawn()
		}
	})
	for i := range kids {
		kids[i] = newActor()
		defer kids[i].stop()
		tok := toks[i]
		kids[i].do(func() { tr.GoStart(tok) })
	}
	script(tr, m, kids, obj)
	return hbViolation(tr, "unsynchronized_release")
}

// CC-005: one receive on a buffered channel pairs with the first send only.
func TestChanBufferedReceivePairsWithOneSender(t *testing.T) {
	ch := make(chan int, 2)
	got := scenario(t, 2, func(tr *Tracker, m *actor, k []*actor, o int) {
		a, b := k[0], k[1]
		a.do(func() { tr.Load(o, "A reads") })
		b.do(func() { tr.ChanSend(ch, "B send #1") })
		a.do(func() { tr.ChanSend(ch, "A send #2") })
		m.do(func() { tr.ChanRecv(ch, "recv #1"); tr.Release(o, "release") })
	})
	if !got {
		t.Fatal("recv pairs with B's send; A's read is unordered with the release: want violation")
	}
}

func TestChanBufferedReceivePairsFirstSender(t *testing.T) {
	ch := make(chan int, 2)
	got := scenario(t, 2, func(tr *Tracker, m *actor, k []*actor, o int) {
		a, b := k[0], k[1]
		a.do(func() { tr.Load(o, "A reads") })
		a.do(func() { tr.ChanSend(ch, "A send #1") })
		b.do(func() { tr.ChanSend(ch, "B send #2") })
		m.do(func() { tr.ChanRecv(ch, "recv #1"); tr.Release(o, "release") })
	})
	if got {
		t.Fatal("recv pairs with A's send, which follows A's read: want no violation")
	}
}

func TestChanReceiveFromOtherChannelDoesNotOrder(t *testing.T) {
	ch, other := make(chan int, 1), make(chan int, 1)
	got := scenario(t, 2, func(tr *Tracker, m *actor, k []*actor, o int) {
		a, b := k[0], k[1]
		a.do(func() { tr.Load(o, "A reads"); tr.ChanSend(other, "A send") })
		b.do(func() { tr.ChanSend(ch, "B send") })
		m.do(func() { tr.ChanRecv(ch, "recv"); tr.Release(o, "release") })
	})
	if !got {
		t.Fatal("want violation")
	}
}

// Unbuffered: the receive is ordered before the send completes.
func TestChanUnbufferedReceiveBeforeSendCompletion(t *testing.T) {
	ch := make(chan int)
	// main reads, receives; the child's send completes afterwards and the
	// child then releases: main's read must be ordered before that release.
	got := scenario(t, 1, func(tr *Tracker, m *actor, k []*actor, o int) {
		c := k[0]
		m.do(func() { tr.Load(o, "main reads") })
		c.do(func() { tr.ChanSend(ch, "send") })
		m.do(func() { tr.ChanRecv(ch, "recv") })
		c.do(func() { tr.Release(o, "release after send completes") })
	})
	if got {
		t.Fatal("unbuffered receive happens before send completion: want no violation")
	}
}

// Buffered: no such edge for an early send.
func TestChanBufferedReceiveDoesNotOrderEarlySend(t *testing.T) {
	ch := make(chan int, 1)
	got := scenario(t, 1, func(tr *Tracker, m *actor, k []*actor, o int) {
		c := k[0]
		m.do(func() { tr.Load(o, "main reads") })
		c.do(func() { tr.ChanSend(ch, "send") })
		m.do(func() { tr.ChanRecv(ch, "recv") })
		c.do(func() { tr.Release(o, "release") })
	})
	if !got {
		t.Fatal("buffered send does not wait for the receive: want violation")
	}
}

func TestChanCloseOrdersReceivers(t *testing.T) {
	ch := make(chan int)
	got := scenario(t, 1, func(tr *Tracker, m *actor, k []*actor, o int) {
		c := k[0]
		c.do(func() { tr.Load(o, "child reads"); tr.ChanClose(ch, "close") })
		m.do(func() { tr.ChanRecv(ch, "recv closed"); tr.Release(o, "release") })
	})
	if got {
		t.Fatal("close happens before a receive that returns because closed")
	}
}

// CC-006: RUnlock -> RLock is not an edge; RUnlock -> Lock and Unlock -> RLock are.
func TestRWMutexReaderToReaderUnordered(t *testing.T) {
	mu := new(int)
	got := scenario(t, 1, func(tr *Tracker, m *actor, k []*actor, o int) {
		g := k[0]
		g.do(func() { tr.SyncRAcquire(mu, "RLock"); tr.Load(o, "read"); tr.SyncRRelease(mu, "RUnlock") })
		m.do(func() { tr.SyncRAcquire(mu, "RLock"); tr.Release(o, "release") })
	})
	if !got {
		t.Fatal("RUnlock does not happen before RLock: want violation")
	}
}

func TestRWMutexWriterUnlockToRLock(t *testing.T) {
	mu := new(int)
	got := scenario(t, 1, func(tr *Tracker, m *actor, k []*actor, o int) {
		g := k[0]
		g.do(func() { tr.SyncAcquire(mu, "Lock"); tr.Store(o, "write"); tr.SyncRelease(mu, "Unlock") })
		m.do(func() { tr.SyncRAcquire(mu, "RLock"); tr.Release(o, "release") })
	})
	if got {
		t.Fatal("Unlock happens before RLock: want no violation")
	}
}

func TestRWMutexRUnlockToLock(t *testing.T) {
	mu := new(int)
	got := scenario(t, 1, func(tr *Tracker, m *actor, k []*actor, o int) {
		g := k[0]
		g.do(func() { tr.SyncRAcquire(mu, "RLock"); tr.Load(o, "read"); tr.SyncRRelease(mu, "RUnlock") })
		m.do(func() { tr.SyncAcquire(mu, "Lock"); tr.Release(o, "release") })
	})
	if got {
		t.Fatal("RUnlock happens before Lock: want no violation")
	}
}

// A receive with no matching instrumented send is a visible gap, never silent.
func TestChanReceiveWithoutStampedSendIsGap(t *testing.T) {
	tr := NewTracker()
	ch := make(chan int, 1)
	ch <- 1 // uninstrumented send
	_ = Recv(tr, ch, "a.go:1")
	if len(tr.Gaps()) == 0 {
		t.Fatal("want a run-time gap for an unmatched receive")
	}
}

func TestChanRecvIgnoresNonChannels(t *testing.T) {
	tr := NewTracker()
	tr.ChanRecv([]int{1}, "a.go:1")
	tr.ChanRecv(nil, "a.go:2")
	tr.ChanRecv(map[string]int{}, "a.go:3")
	if len(tr.Gaps()) != 0 {
		t.Fatalf("non-channels must be ignored: %v", tr.Gaps())
	}
}

// Happens-before tracking for the native shadow runtime.
//
// Synchronization events (goroutine spawn, WaitGroup Done/Wait, channel
// send/receive/close, mutex Lock/Unlock) are folded into per-goroutine
// vector clocks. A logical release is only safe if every earlier access by
// another goroutine happens-before it; otherwise the release is unordered
// with that access even when the observed schedule happened to be benign.
//
// The clocks are joined, never narrowed: an acquire merges everything
// released on the same synchronization object so far. This can over-order
// (hide a violation) but never invents one, so reports stay actionable.
package nativeshadow

import (
	"bytes"
	"fmt"
	"reflect"
	"runtime"
	"strconv"
)

// vclock is a vector clock keyed by goroutine index.
type vclock map[int]int

func (c vclock) clone() vclock {
	out := make(vclock, len(c))
	for k, v := range c {
		out[k] = v
	}
	return out
}

func (c vclock) join(o vclock) {
	for k, v := range o {
		if v > c[k] {
			c[k] = v
		}
	}
}

// orderedBefore reports whether an event stamped (g, at) is covered by c.
func (c vclock) covers(g, at int) bool { return c[g] >= at }

// accessRecord is one observed access with the accessor's clock.
type accessRecord struct {
	g   int
	at  int
	pos string
}

// hbState holds goroutine clocks and synchronization-object clocks.
type hbState struct {
	gids  map[uint64]int // runtime goroutine id -> dense index
	clock map[int]vclock
	syncs map[any]vclock
	// rsyncs holds RWMutex read-unlock clocks: only a later write Lock
	// acquires them, never a reader (RUnlock -> RLock is not an edge).
	rsyncs map[any]vclock
	chans  map[uintptr]*chanClock
	gaps   []string               // modelling gaps observed at run time (deduplicated)
	acc    map[int][]accessRecord // allocation id -> accesses
}

func newHB() *hbState {
	return &hbState{
		gids:   map[uint64]int{},
		clock:  map[int]vclock{},
		syncs:  map[any]vclock{},
		rsyncs: map[any]vclock{},
		chans:  map[uintptr]*chanClock{},
		acc:    map[int][]accessRecord{},
	}
}

// goid parses the current goroutine id from the stack header. The shadow
// runtime is a diagnostic tool, so the cost is acceptable and it avoids
// changing any signature of the instrumented program.
func goid() uint64 {
	var buf [64]byte
	b := buf[:runtime.Stack(buf[:], false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); i >= 0 {
		b = b[:i]
	}
	n, _ := strconv.ParseUint(string(b), 10, 64)
	return n
}

// cur returns the dense index and clock of the calling goroutine.
// The caller must hold tr.mu.
func (h *hbState) cur() (int, vclock) {
	id := goid()
	g, ok := h.gids[id]
	if !ok {
		g = len(h.gids)
		h.gids[id] = g
		h.clock[g] = vclock{g: 1}
	}
	return g, h.clock[g]
}

func (h *hbState) tick() (int, vclock) {
	g, c := h.cur()
	c[g]++
	return g, c
}

// GoSpawn is called by the parent immediately before a go statement. The
// returned token carries the parent's clock to the child.
func (tr *Tracker) GoSpawn() any {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	tr.recordSync("spawn", "")
	return c.clone()
}

// GoStart is called first in the child goroutine with the spawn token.
func (tr *Tracker) GoStart(token any) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	if t, ok := token.(vclock); ok {
		c.join(t)
	}
	tr.recordSync("start", "")
}

// SyncRelease publishes the caller's clock on a synchronization object
// (WaitGroup.Done, channel send/close, Mutex.Unlock).
func (tr *Tracker) SyncRelease(obj any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	sc := tr.hb.syncs[obj]
	if sc == nil {
		sc = vclock{}
		tr.hb.syncs[obj] = sc
	}
	sc.join(c)
	tr.recordSync("signal", pos)
}

// SyncAcquire merges a synchronization object's clock into the caller
// (WaitGroup.Wait, channel receive, Mutex.Lock).
func (tr *Tracker) SyncAcquire(obj any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	if sc := tr.hb.syncs[obj]; sc != nil {
		c.join(sc)
	}
	// A write Lock (or Wait) also acquires every RUnlock since the object
	// was created; a plain mutex or WaitGroup has none.
	if sc := tr.hb.rsyncs[obj]; sc != nil {
		c.join(sc)
	}
	tr.recordSync("wait", pos)
}

// SyncRAcquire is RWMutex.RLock: it acquires the last writer's Unlock but
// no other reader's RUnlock.
func (tr *Tracker) SyncRAcquire(obj any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	if sc := tr.hb.syncs[obj]; sc != nil {
		c.join(sc)
	}
	tr.recordSync("rwait", pos)
}

// SyncRRelease is RWMutex.RUnlock: it releases only to a later write Lock.
func (tr *Tracker) SyncRRelease(obj any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	sc := tr.hb.rsyncs[obj]
	if sc == nil {
		sc = vclock{}
		tr.hb.rsyncs[obj] = sc
	}
	sc.join(c)
	tr.recordSync("rsignal", pos)
}

// chanClock matches sends and receives of one channel per message, the way
// the Go memory model does, instead of merging every sender into one clock.
//
// The k-th send is synchronized before the k-th receive completes. The k-th
// receive is synchronized before the (k+cap)-th send completes (for an
// unbuffered channel: before the matching send completes). close is
// synchronized before a receive that returns because the channel is closed.
//
// Sends are stamped before the real send and receives after the real
// receive, so pairing is by arrival order of the stamps, which is the order
// the runtime queues blocked goroutines in. The window between a stamp and
// the real operation can mispair two racing senders; that only ever adds or
// drops an edge between the two racing goroutines.
type chanClock struct {
	cap    int
	nsend  int
	nrecv  int
	sends  map[int]sendStamp // k -> stamp of the k-th send, until received
	sendG  map[int]int       // k -> goroutine of the k-th send, until its receive is stamped
	recvs  map[int]vclock    // k -> clock of the k-th receive, until send k+cap is stamped
	closed vclock
}

type sendStamp struct {
	g int
	c vclock
}

// isChan reports whether v is a non-nil channel. Range loops hand every
// ranged operand to ChanRecv, so non-channels must be ignored cheaply.
func isChan(v any) bool {
	return v != nil && reflect.TypeOf(v).Kind() == reflect.Chan && !reflect.ValueOf(v).IsNil()
}

// noteGap records a run-time modelling gap once.
func (h *hbState) noteGap(msg string) {
	for _, g := range h.gaps {
		if g == msg {
			return
		}
	}
	h.gaps = append(h.gaps, msg)
}

// Gaps returns the modelling gaps observed at run time: channel operations
// the instrumentation did not see. A run with gaps is never complete.
func (tr *Tracker) Gaps() []string {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]string{}, tr.hb.gaps...)
}

// Recv is `<-ch` as an expression: the receive, then its stamp.
func Recv[T any](tr *Tracker, ch <-chan T, pos string) T {
	v := <-ch
	tr.ChanRecv(ch, pos)
	return v
}

// Recv2 is `v, ok := <-ch`.
func Recv2[T any](tr *Tracker, ch <-chan T, pos string) (T, bool) {
	v, ok := <-ch
	tr.ChanRecv(ch, pos)
	return v, ok
}

// chanOf keys a channel by its runtime identity, so chan T, <-chan T and
// chan<- T views of one channel share a clock.
func (h *hbState) chanOf(ch any) *chanClock {
	v := reflect.ValueOf(ch)
	key := v.Pointer()
	cc := h.chans[key]
	if cc == nil {
		cc = &chanClock{cap: v.Cap(), sends: map[int]sendStamp{}, sendG: map[int]int{}, recvs: map[int]vclock{}}
		h.chans[key] = cc
	}
	return cc
}

// ChanSend is called immediately before a channel send.
func (tr *Tracker) ChanSend(ch any, pos string) {
	if !isChan(ch) {
		return
	}
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	g, c := tr.hb.tick()
	cc := tr.hb.chanOf(ch)
	cc.nsend++
	k := cc.nsend
	cc.sends[k] = sendStamp{g: g, c: c.clone()}
	// Receive k-cap completes before this send does.
	if rc, ok := cc.recvs[k-cc.cap]; ok {
		c.join(rc)
		delete(cc.recvs, k-cc.cap)
	} else {
		cc.sendG[k] = g
	}
	tr.recordSync("signal", pos)
}

// ChanRecv is called immediately after a channel receive completes.
func (tr *Tracker) ChanRecv(ch any, pos string) {
	if !isChan(ch) {
		return
	}
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	cc := tr.hb.chanOf(ch)
	k := cc.nrecv + 1
	if st, ok := cc.sends[k]; ok {
		cc.nrecv = k
		delete(cc.sends, k)
		c.join(st.c)
		// This receive completes before send k+cap does.
		if sg, ok := cc.sendG[k+cc.cap]; ok {
			delete(cc.sendG, k+cc.cap)
			tr.hb.clock[sg].join(c)
		} else {
			cc.recvs[k+cc.cap] = c.clone()
		}
	} else if cc.closed != nil {
		c.join(cc.closed)
	} else {
		tr.hb.noteGap("channel receive at " + pos + " matches no instrumented send (send in a select case, another package, or runtime code); the happens-before edge is not modelled")
	}
	tr.recordSync("wait", pos)
}

// ChanClose is called immediately before close(ch).
func (tr *Tracker) ChanClose(ch any, pos string) {
	if !isChan(ch) {
		return
	}
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	_, c := tr.hb.tick()
	cc := tr.hb.chanOf(ch)
	if cc.closed == nil {
		cc.closed = vclock{}
	}
	cc.closed.join(c)
	tr.recordSync("signal", pos)
}

func (tr *Tracker) recordSync(kind, pos string) {
	g, _ := tr.hb.cur()
	tr.events = append(tr.events, Event{
		Seq: len(tr.events) + 1, Goroutine: g, Kind: kind, Pos: pos,
	})
}

// noteAccess stamps an access with the caller's clock and returns the
// goroutine index. Caller holds tr.mu.
func (tr *Tracker) noteAccess(id int, pos string) int {
	g, c := tr.hb.tick()
	tr.hb.acc[id] = append(tr.hb.acc[id], accessRecord{g: g, at: c[g], pos: pos})
	return g
}

// checkReleaseOrdering flags earlier accesses by other goroutines that do
// not happen-before the release. Caller holds tr.mu.
func (tr *Tracker) checkReleaseOrdering(id int, pos string) int {
	g, c := tr.hb.tick()
	for _, a := range tr.hb.acc[id] {
		if a.g != g && !c.covers(a.g, a.at) {
			tr.recordViolation("unsynchronized_release",
				fmt.Sprintf("release of object #%d at %s is not ordered after access by goroutine G%d at %s (allocated at %s)", id, pos, a.g, a.pos, tr.objs[id].AllocPos),
				fmt.Sprintf("#%d", id), pos,
				"no synchronization orders the release after the access; the access may follow the release in another schedule")
			break
		}
	}
	return g
}

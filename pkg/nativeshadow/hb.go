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
	acc   map[int][]accessRecord // allocation id -> accesses
}

func newHB() *hbState {
	return &hbState{
		gids:  map[uint64]int{},
		clock: map[int]vclock{},
		syncs: map[any]vclock{},
		acc:   map[int][]accessRecord{},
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
	tr.recordSync("wait", pos)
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

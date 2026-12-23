package frontend_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/model/frontend"
)

func TestTranslateBasic(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func consume(v []byte) {
	println("consumed")
}

func main() {
	v := make([]byte, 10)
	go consume(v)
	// No wait, so the child might read after release
}`,
	}

	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}

	if prog == nil {
		t.Fatal("expected program, got nil")
	}

	if len(prog.Functions) == 0 {
		t.Fatal("expected at least one function")
	}

	// The model should detect that consuming without waiting is unsafe
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict for unsafe consume pattern")
	}
	if len(v.Errors) == 0 {
		t.Error("expected a replayable ownership violation for the unjoined spawn")
	}
}

func TestTranslateWithWait(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func consume(v []byte, wg *sync.WaitGroup) {
	defer wg.Done()
	println("consumed")
}

func main() {
	var wg sync.WaitGroup
	v := make([]byte, 10)
	wg.Add(1)
	go consume(v, &wg)
	wg.Wait()
	// Now it's safe to read
}`,
	}

	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}

	if prog == nil {
		t.Fatal("expected program, got nil")
	}

	// The model should detect that waiting makes it safe
	v := model.Verify(prog, model.Options{})
	if !v.Sound {
		t.Errorf("expected sound verdict for safe consume with wait, got errors: %+v", v.Errors)
	}
	if len(v.Errors) != 0 {
		t.Errorf("expected no violations, got %+v", v.Errors)
	}
}

func TestTranslateChannel(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func main() {
	v := make([]byte, 4)
	ch := make(chan []byte, 1)
	ch <- v
	// Channel has a value but no receiver
}`,
	}

	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}

	if prog == nil {
		t.Fatal("expected program, got nil")
	}

	// The model should detect the outstanding channel value
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict for unreceived channel value")
	}
	if len(v.Errors) == 0 {
		t.Error("expected a replayable ownership violation for the channel send")
	}
}

// A send and receive on a struct-field channel synchronise on the field
// identity, and a WaitGroup reached through a struct field resolves the
// same way; neither is an unknown identity.
func TestTranslateStructFieldChannelAndWaitGroup(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

type W struct {
	done chan []byte
	wg   sync.WaitGroup
}

func main() {
	var w W
	w.done = make(chan []byte, 1)
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		v := make([]byte, 4)
		w.done <- v
	}()
	got := <-w.done
	w.wg.Wait()
	_ = got[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	if prog == nil {
		t.Fatal("expected program, got nil")
	}
	// The send, receive and WaitGroup calls on w.done / w.wg must all
	// resolve to one channel identity and one group identity, in both
	// functions. (Ownership aliasing of the captured w itself is a
	// separate, pre-existing model limitation, so this asserts the
	// identity join, not a sound verdict.)
	var chanNames, groupNames map[string]bool
	chanNames, groupNames = map[string]bool{}, map[string]bool{}
	ops := map[model.Op]int{}
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			ops[in.Op]++
			switch in.Op {
			case model.OpSend, model.OpReceive:
				if in.Chan == "" {
					t.Errorf("%s: %s without a channel identity: %+v", fn.Name, in.Op, in)
				}
				chanNames[in.Chan] = true
			case model.OpAdd, model.OpSignal, model.OpWait:
				if in.Ptr == "" {
					t.Errorf("%s: %s without a group identity: %+v", fn.Name, in.Op, in)
				}
				groupNames[in.Ptr] = true
			}
		}
	}
	for _, op := range []model.Op{model.OpSend, model.OpReceive, model.OpAdd, model.OpSignal, model.OpWait} {
		if ops[op] != 1 {
			t.Errorf("want exactly one %s emitted, got %d (ops %v)", op, ops[op], ops)
		}
	}
	if len(chanNames) != 1 {
		t.Errorf("struct-field channel must have one identity, got %v", chanNames)
	}
	if len(groupNames) != 1 {
		t.Errorf("struct-field WaitGroup must have one identity, got %v", groupNames)
	}
}

// Nested fields (o.inner.done) get fresh FieldAddr instructions per
// access in SSA; the field identity must still be one per (root, path).
func TestTranslateNestedStructFieldChannel(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

type Inner struct{ done chan []byte }

type Outer struct{ inner Inner }

func main() {
	var o Outer
	o.inner.done = make(chan []byte, 1)
	v := make([]byte, 4)
	o.inner.done <- v
	got := <-o.inner.done
	_ = got[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	chanNames := map[string]bool{}
	var sends, receives int
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			switch in.Op {
			case model.OpSend:
				sends++
				chanNames[in.Chan] = true
			case model.OpReceive:
				receives++
				chanNames[in.Chan] = true
			}
		}
	}
	if sends != 1 || receives != 1 || len(chanNames) != 1 {
		t.Errorf("nested field send/receive must share one identity: sends=%d receives=%d chans=%v", sends, receives, chanNames)
	}
}

// A struct passed as a parameter aliases the caller's field identities:
// the callee's send and the caller's receive use one channel identity.
func TestTranslateStructFieldChannelViaParameter(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

type W struct{ done chan []byte }

func send(w *W, v []byte) { w.done <- v }

func main() {
	w := &W{done: make(chan []byte, 1)}
	v := make([]byte, 4)
	send(w, v)
	got := <-w.done
	_ = got[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	chanNames := map[string]bool{}
	var sends, receives int
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			switch in.Op {
			case model.OpSend:
				sends++
				chanNames[in.Chan] = true
			case model.OpReceive:
				receives++
				chanNames[in.Chan] = true
			}
		}
	}
	if sends != 1 || receives != 1 || len(chanNames) != 1 {
		t.Errorf("parameter-passed field send/receive must share one identity: sends=%d receives=%d chans=%v", sends, receives, chanNames)
	}
}

// A by-value sub-struct argument shifts the field path: send(o.inner,
// v) must alias the caller's o.inner.done identity onto the
// parameter's done field, not seed a second identity.
func TestTranslateNestedFieldViaByValueParameter(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

type Inner struct{ done chan []byte }

type Outer struct{ inner Inner }

func send(i Inner, v []byte) { i.done <- v }

func main() {
	var o Outer
	o.inner.done = make(chan []byte, 1)
	v := make([]byte, 4)
	send(o.inner, v)
	got := <-o.inner.done
	_ = got[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	chanNames := map[string]bool{}
	var sends, receives int
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			switch in.Op {
			case model.OpSend:
				sends++
				chanNames[in.Chan] = true
			case model.OpReceive:
				receives++
				chanNames[in.Chan] = true
			}
		}
	}
	if sends != 1 || receives != 1 || len(chanNames) != 1 {
		t.Errorf("by-value nested field send/receive must share one identity: sends=%d receives=%d chans=%v", sends, receives, chanNames)
	}
}

// Non-zero field indices with sibling sub-structs: send(o.x, v) must
// alias x.second only, never y.first. This pins the root-to-leaf
// path order in field identities.
func TestTranslateNestedFieldViaByValueParameterDistinctIndices(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

type Inner struct {
	pad    int
	first  chan []byte
	second chan []byte
}

type Outer struct {
	pad int
	x   Inner
	y   Inner
}

func send(i Inner, v []byte) { i.second <- v }

func main() {
	var o Outer
	o.x.second = make(chan []byte, 1)
	o.y.first = make(chan []byte, 1)
	v := make([]byte, 4)
	send(o.x, v)
	got := <-o.x.second
	_ = got[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	chanNames := map[string]bool{}
	var sends, receives int
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			switch in.Op {
			case model.OpSend:
				sends++
				chanNames[in.Chan] = true
			case model.OpReceive:
				receives++
				chanNames[in.Chan] = true
			}
		}
	}
	if sends != 1 || receives != 1 || len(chanNames) != 1 {
		t.Errorf("send(o.x) must alias only x.second: sends=%d receives=%d chans=%v", sends, receives, chanNames)
	}
}

// Two distinct struct instances must not merge into one field identity.
func TestTranslateDistinctStructInstancesDoNotMerge(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

type W struct{ done chan []byte }

func exchange(w *W) []byte {
	v := make([]byte, 4)
	w.done <- v
	return <-w.done
}

func main() {
	a := &W{done: make(chan []byte, 1)}
	b := &W{done: make(chan []byte, 1)}
	_ = exchange(a)
	_ = exchange(b)
}`,
	}
	_, unsupported := frontend.Translate(src)
	// One parameter cannot alias two distinct field identities, so the
	// frontend must fail closed rather than merge the instances into
	// one channel (which would fabricate synchronisation).
	if len(unsupported) == 0 || !strings.Contains(strings.Join(unsupported, "; "), "multiple synchronization identities") {
		t.Fatalf("expected fail-closed multiple-identity report, got %v", unsupported)
	}
}

func TestTranslateVariableMakeSlice(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func consume(v []byte) {
	println("consumed")
}

func main() {
	n := 10
	v := make([]byte, n)
	go consume(v)
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict for unjoined variable-size make")
	}
	if len(v.Errors) == 0 {
		t.Error("expected a replayable ownership violation")
	}
}

func TestTranslateClosureSpawnUnjoined(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func main() {
	v := make([]byte, 10)
	go func() {
		println(v[0])
	}()
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict for unjoined closure spawn")
	}
	if len(v.Errors) == 0 {
		t.Error("expected a replayable ownership violation for the closure capture")
	}
}

func TestTranslateClosureJoined(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func main() {
	var wg sync.WaitGroup
	v := make([]byte, 10)
	wg.Add(1)
	go func(b []byte) {
		defer wg.Done()
		println(b[0])
	}(v)
	wg.Wait()
	_ = v[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if !v.Sound {
		t.Errorf("expected sound verdict for joined closure spawn, got errors: %+v", v.Errors)
	}
}

func TestTranslateChangeTypeAlias(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

type payload []byte

func consume(v []byte) {
	println(v[0])
}

func main() {
	v := payload(make([]byte, 10))
	go consume([]byte(v))
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict: converted alias must still borrow the allocation at spawn")
	}
	if len(v.Errors) == 0 {
		t.Error("expected a replayable ownership violation")
	}
}

func TestTranslateTuplePairJoined(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func pair(n int) ([]byte, int) {
	b := make([]byte, n)
	b[0] = 7
	return b, 42
}

func reader(p []byte, wg *sync.WaitGroup) {
	v := p[0]
	_ = v
	wg.Done()
}

func main() {
	var wg sync.WaitGroup
	v, _ := pair(10)
	wg.Add(1)
	go reader(v, &wg)
	wg.Wait()
	_ = v[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if !v.Sound {
		t.Errorf("expected sound verdict for joined tuple-pair spawn (extract alias must bind), got errors: %+v", v.Errors)
	}
}

func TestTranslateGenericsJoined(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func buildG[T any](n int, v T) []T {
	b := make([]T, n)
	b[0] = v
	return b
}

func readerG[T any](p []T, wg *sync.WaitGroup) {
	_ = p[0]
	wg.Done()
}

func main() {
	var wg sync.WaitGroup
	v := buildG[byte](4, 11)
	wg.Add(1)
	go readerG(v, &wg)
	wg.Wait()
	_ = v[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if !v.Sound {
		t.Errorf("expected sound verdict for joined generic spawn, got errors: %+v", v.Errors)
	}
}

func TestTranslateMethodSpawnJoined(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

type worker struct{}

func (worker) run(p []byte, wg *sync.WaitGroup) {
	_ = p[0]
	wg.Done()
}

func main() {
	var wg sync.WaitGroup
	var w worker
	v := make([]byte, 10)
	wg.Add(1)
	go w.run(v, &wg)
	wg.Wait()
	_ = v[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if !v.Sound {
		t.Errorf("expected sound verdict for joined method spawn, got errors: %+v", v.Errors)
	}
}

func TestTranslateCapturedChannelFailsClosed(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func main() {
	ch := make(chan []byte, 1)
	v := make([]byte, 4)
	ch <- v
	go func() {
		p := <-ch
		_ = p[0]
	}()
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if prog == nil {
		t.Fatal("expected program, got nil")
	}
	// A channel captured by a closure is materialised through a memory
	// slot the model does not track, so the identity is unresolved and
	// the shape must fail closed rather than be silently mis-modelled.
	if len(unsupported) == 0 {
		t.Fatal("expected captured-channel shape to be reported as unsupported")
	}
	joined := ""
	for _, u := range unsupported {
		joined += u + " "
	}
	if !strings.Contains(joined, "store of synchronization identity into memory") {
		t.Errorf("unsupported %q, want store of synchronization identity into memory", joined)
	}
	if !strings.Contains(joined, "receive from unknown channel identity") {
		t.Errorf("unsupported %q, want receive from unknown channel identity", joined)
	}
	// An unsupported translation must not produce a sound verdict.
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsupported capture to fail closed, not report sound")
	}
}

func TestTranslateConditionalEarlyDoneUnsound(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func child(p []byte, wg *sync.WaitGroup, early bool) {
	if early {
		wg.Done()
	}
	println(p[0])
	if !early {
		wg.Done()
	}
}

func main() {
	var wg sync.WaitGroup
	v := make([]byte, 10)
	wg.Add(1)
	go child(v, &wg, true)
	wg.Wait()
	_ = v[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Fatal("expected unsound verdict: early Done lets parent release before child read")
	}
	found := false
	for _, e := range v.Errors {
		if e.Code == "use_after_free" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected use_after_free, got %+v", v.Errors)
	}
}

func TestTranslateConditionalAccessSound(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func child(p []byte, wg *sync.WaitGroup) {
	if len(p) > 0 {
		println(p[0])
	} else {
		println("empty")
	}
	wg.Done()
}

func main() {
	var wg sync.WaitGroup
	v := make([]byte, 10)
	wg.Add(1)
	go child(v, &wg)
	wg.Wait()
	_ = v[0]
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	v := model.Verify(prog, model.Options{})
	if !v.Sound {
		t.Errorf("expected sound verdict for access-before-Done on both branches, got errors: %+v", v.Errors)
	}
}

func TestTranslateUnsupportedLoopFailsClosed(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func main() {
	v := make([]byte, 10)
	for i := 0; i < len(v); i++ {
		println(v[i])
	}
}`,
	}

	prog, unsupported := frontend.Translate(src)
	if prog == nil {
		t.Fatal("expected program, got nil")
	}
	if len(unsupported) == 0 {
		t.Fatal("expected loop control flow to be reported as unsupported")
	}
	if len(prog.Unsupported) == 0 {
		t.Fatal("expected program to record unsupported constructs")
	}

	// Unsupported shapes must fail closed rather than produce a sound verdict.
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsupported loop control flow to fail closed")
	}
}

// Every SSA instruction the translator has no rule for must be recorded
// against the function that holds it, or the checker would report on a program
// it did not fully read (#120, M43).
func TestTranslateUnknownInstructionIsRecorded(t *testing.T) {
	for name, body := range map[string]string{
		"map store":     "m := map[int][]byte{}\n\tm[0] = v",
		"map lookup":    "m := map[int][]byte{}\n\t_ = m[len(v)]",
		"select":        "c := make(chan []byte, 1)\n\tselect {\n\tcase c <- v:\n\tdefault:\n\t}",
		"array pointer": "_ = (*[4]byte)(v)[1]",
	} {
		t.Run(name, func(t *testing.T) {
			prog, unsupported := frontend.Translate(map[string]string{
				"main.go": "package main\n\nfunc main() {\n\tv := make([]byte, 10)\n\t" + body + "\n}\n",
			})
			for _, u := range unsupported {
				if strings.Contains(u, "main: unsupported instruction *ssa.") {
					if len(prog.UnsupportedByFunc["main"]) == 0 {
						t.Errorf("not recorded against main: %v", prog.UnsupportedByFunc)
					}
					return
				}
			}
			t.Errorf("no unsupported instruction recorded: %v", unsupported)
		})
	}
}

func TestTranslateInterfaceBoxedReference(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

func use(v any) {
	_ = v
}

func main() {
	v := make([]byte, 4)
	var i any
	i = v
	use(i)
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if len(unsupported) != 0 {
		t.Fatalf("unexpected unsupported constructs: %v", unsupported)
	}
	if prog == nil {
		t.Fatal("expected program, got nil")
	}
	// Boxing a reference into an interface is modelled as an alias: the
	// interface denotes the same object, so releasing the object while
	// the interface is live is a surviving-alias violation.
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Error("expected unsound verdict: the interface holds a surviving alias of the object")
	}
	if len(v.Errors) == 0 {
		t.Error("expected a replayable ownership violation for the boxed reference")
	}
}

func TestTranslateInterfaceBoxedIdentityFailsClosed(t *testing.T) {
	src := map[string]string{
		"main.go": `
package main

import "sync"

func main() {
	var wg sync.WaitGroup
	var i any
	i = &wg
	_ = i
}`,
	}
	prog, unsupported := frontend.Translate(src)
	if prog == nil {
		t.Fatal("expected program, got nil")
	}
	// Boxing a synchronization identity (WaitGroup) into an interface is
	// not tracked, so the translation must fail closed.
	joined := ""
	for _, u := range unsupported {
		joined += u + " "
	}
	if !strings.Contains(joined, "boxing of synchronization identity into an interface") {
		t.Errorf("unsupported %q, want boxing of synchronization identity into an interface", joined)
	}
}

// CC-010 (#92): an unbuffered handshake before the real work must not stop
// the exploration. The fixture's tail is the CC-001 pattern, which the
// model flags with capacity 1; with capacity 0 it used to report a sound,
// complete run after two steps.
func TestUnbufferedHandshakeDoesNotHideLaterViolations(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "channel_unbuffered_handshake", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	if !strings.Contains(src, "make(chan []byte)") {
		t.Fatal("fixture must declare an unbuffered channel")
	}
	verdict := func(src string) *model.Verdict {
		prog, _ := frontend.Translate(map[string]string{"main.go": src})
		return model.Verify(prog, model.Options{})
	}
	buffered := verdict(strings.Replace(src, "make(chan []byte)", "make(chan []byte, 1)", 1))
	unbuffered := verdict(src)
	if len(buffered.Errors) == 0 {
		t.Fatalf("control: the capacity-1 program must report violations: %+v", buffered)
	}
	if len(unbuffered.Errors) == 0 {
		t.Fatalf("unbuffered: violations lost (sound=%v complete=%v bounds=%+v)", unbuffered.Sound, unbuffered.Complete, unbuffered.Bounds)
	}
	if unbuffered.Bounds.StepsTaken <= 2 {
		t.Fatalf("exploration stopped after %d steps", unbuffered.Bounds.StepsTaken)
	}
}

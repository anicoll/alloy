package reuse

import (
	"strconv"
	"strings"
	"testing"
)

// A kept slice field's elements must not stay reachable while the loop is
// idle (RT-001, #121). Only a decoder fills such a field, and decode loops
// are declined by the re-entry proof, so this runs below it.
const retentionProgram = `package main

import (
	"encoding/json"
	"fmt"
	"runtime"
	"runtime/metrics"
	"strings"
	"time"
)

type Elem struct{ Refs []*int }

type Doc struct {
	ID    int
	Elems []Elem
}

var sink int

func fallThrough(reqs <-chan []byte) {
	for data := range reqs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		for i := range d.Elems {
			sink += len(d.Elems[i].Refs)
		}
	}
}

func continued(reqs <-chan []byte) {
	for data := range reqs {
		var d Doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		for i := range d.Elems {
			sink += len(d.Elems[i].Refs)
		}
		if len(d.Elems) > 0 {
			continue
		}
		sink++
	}
}

func input() []byte {
	refs := "[" + strings.Repeat("null,", 1<<20) + "null]"
	return []byte("{\"Elems\":[{\"Refs\":" + refs + "},{\"Refs\":" + refs + "}]}")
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

func idle() {
	runtime.GC()
	runtime.GC()
	s := []metrics.Sample{{Name: "/gc/scan/heap:bytes"}}
	metrics.Read(s)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	fmt.Println(m.HeapAlloc>>20, s[0].Value.Uint64()>>20)
}

func main() {
	for _, serve := range []func(<-chan []byte){fallThrough, continued} {
		reqs := make(chan []byte)
		done := make(chan bool)
		go func() {
			serve(reqs)
			done <- true
		}()
		reqs <- input()
		waitIdle()
		idle()
		close(reqs)
		<-done
	}
}
`

func TestRetainedFieldsDoNotPinReferentsWhileIdle(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, retentionProgram)
	res, _ := typedRewrite(t, dir, "decoder_no_retain")
	for _, fn := range []string{"fallThrough", "continued"} {
		if s := typedSite(res, fn, "record"); s == nil || !s.Transformed || len(s.RetainedFields) != 1 {
			t.Fatalf("premise: %s must keep its slice field: %+v", fn, s)
		}
	}
	stock := strings.Fields(runProgram(t, dir, ""))
	got := strings.Fields(runProgram(t, dir, overlayFor(t, res)))
	if len(stock) != 4 || len(got) != 4 {
		t.Fatalf("unexpected output: %q %q", stock, got)
	}
	for i := range stock {
		s, _ := strconv.Atoi(stock[i])
		g, err := strconv.Atoi(got[i])
		if err != nil || g > s+2 {
			t.Errorf("idle heap/scan MiB: rewritten %v exceeds stock %v", got, stock)
			break
		}
	}
}

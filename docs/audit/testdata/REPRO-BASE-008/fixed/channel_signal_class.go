package main

// Fixture 5: Scalar channel signal before final access
// A channel signals completion before the final access happens. The
// worker releases buf when it finishes, and the scalar signal does not
// make main's later access safe, so main's access is a use after free.
//
// (REPRO-BASE-008/fixed: close(finished) moved after worker() returns, so the
// instrumented scope-exit release of buf is ordered before main's access.)
// The violating schedule is forced: main waits on a second channel until
// the worker is entirely done, then accesses buf, and the program exits
// only after that. The unsynchronised variant is kept in
// channel_signal_class_unsync.

var done chan bool
var finished chan struct{}
var buf []byte

func worker() {
	buf = make([]byte, 128)

	// Signal completion before accessing
	done <- true

	// But then access the buffer
	if len(buf) > 0 {
		_ = buf[0]
	}
}

func main() {
	done = make(chan bool)
	finished = make(chan struct{})

	go func() { worker(); close(finished) }()

	// Receive the scalar signal
	<-done

	// Deterministically let the worker run to completion first
	<-finished

	// Access after the worker has finished
	if len(buf) > 0 {
		_ = buf[0]
	}
}

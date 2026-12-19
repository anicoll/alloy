package main

// Identity flows through a call result the instrumentation cannot follow.
// It must be reported as an explicit gap rather than silently untracked.

func head(b []byte) []byte { return b[:4] }

func main() {
	data := make([]byte, 64)
	h := head(data)
	data = nil
	_ = h[0]
}

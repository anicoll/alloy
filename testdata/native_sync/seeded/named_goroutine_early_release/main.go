package main

// A named goroutine call keeps a reference and reads it after the parent has
// released the allocation. The spawn must be tracked so the violation is
// attributed to the access, not reported as an instrumentation gap.

func reader(b []byte, gate, fin chan struct{}) {
	<-gate
	_ = b[0]
	close(fin)
}

func main() {
	data := make([]byte, 64)
	keep := data
	gate := make(chan struct{})
	fin := make(chan struct{})

	go reader(keep, gate, fin)

	data = nil // premature release
	close(gate)
	<-fin
}

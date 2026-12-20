package main

import "syscall"

func use(b []byte) int { return int(b[0]) }

// Exits through a path the instrumentation cannot intercept: the run never
// reports, so it must not be called clean.
func main() {
	b := make([]byte, 8)
	b[0] = 1
	syscall.Exit(use(b) - 1)
}

package main

import "sync"

// sync.WaitGroup.Go (Go 1.25): Done is implicit and the goroutine start is
// not a go statement, so the shadow runtime sees neither an edge into the
// child nor a release at its end. The program is correctly synchronized.
func main() {
	data := make([]byte, 64)
	keep := data
	var wg sync.WaitGroup
	wg.Go(func() { _ = keep[0] })
	wg.Wait()
	data = nil
}

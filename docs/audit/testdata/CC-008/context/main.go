package main

import (
	"context"
)

// context cancellation and sync.Once are synchronization the shadow runtime has no events for.
func main() {
	data := make([]byte, 64)
	keep := data
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		_ = keep[0]
		cancel()
	}()
	<-ctx.Done()
	data = nil
}

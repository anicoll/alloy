package main

import (
	"sync/atomic"
)

// The only ordering between the child's read and the parent's release is an
// atomic flag, which is a synchronization the shadow runtime does not model.
// The release is therefore reported as unordered with the access.

func main() {
	data := make([]byte, 64)
	var flag int32

	go func() {
		_ = data[0]
		atomic.StoreInt32(&flag, 1)
	}()

	for atomic.LoadInt32(&flag) == 0 {
	}
	data = nil // release, ordered only by an unmodelled atomic
}

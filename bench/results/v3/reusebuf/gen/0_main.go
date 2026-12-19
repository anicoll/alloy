// Command reusebuf is the backend-example workload for issue #20: a message
// pipeline whose per-message temporary buffer is the pattern `golife reuse`
// rewrites automatically. One operation processes a batch of 64 messages.
//
// Modes: stock (the transformation input) and hand-reuse (a hand-written
// reusable buffer). The "generated" configuration is the stock source built
// with the overlay that `golife reuse -out` emits.
package main

import (
	"flag"

	"github.com/anicoll/alloy/bench/internal/measure"
)

const batch = 64

func consume(b []byte) {
	h := uint64(1469598103934665603)
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	measure.Mix(h)
}

// process is the transformation input: one temporary buffer per message.
func process(messages [][]byte) {
	var alloyReuseStorage []byte
	for _, message := range messages {
		alloyReuseN := len(message)
		var buffer []byte
		if alloyReuseN >= 0 && alloyReuseN <= alloyReuseMaxRetain {
			if alloyReuseStorage == nil || cap(alloyReuseStorage) < int(alloyReuseN) {
				alloyReuseStorage = make([]byte, alloyReuseN)
			}
			buffer = alloyReuseStorage[:alloyReuseN:alloyReuseN]
		} else {
			buffer = make([]byte, alloyReuseN)
		}

		copy(buffer, message)
		consume(buffer)
	}
}

// processHand is the manual optimisation of process.
func processHand(messages [][]byte) {
	var storage []byte
	for _, message := range messages {
		if cap(storage) < len(message) {
			storage = make([]byte, len(message))
		}
		buffer := storage[:len(message)]

		copy(buffer, message)
		consume(buffer)
	}
}

// buildMessages makes a deterministic corpus of 64 B – 8 KiB messages.
func buildMessages(n int, seed int64) [][]byte {
	r := measure.NewRand(seed)
	msgs := make([][]byte, n)
	for i := range msgs {
		m := make([]byte, 64+int(r.Next()%8128))
		for j := range m {
			m[j] = byte(r.Next())
		}
		msgs[i] = m
	}
	return msgs
}

func main() {
	f := measure.Register()
	flag.Parse()
	run := process
	switch f.Mode {
	case "stock":
	case "hand-reuse":
		run = processHand
	default:
		panic("unknown mode " + f.Mode)
	}
	msgs := buildMessages(4096, f.Seed)
	measure.Run("reusebuf", f, func(i int) {
		start := (i * batch) % (len(msgs) - batch)
		run(msgs[start : start+batch])
	})
}

// alloyReuseMaxRetain bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain = 1048576

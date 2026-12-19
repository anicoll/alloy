// Command compress is a compression workload: blocks are defensively copied
// into a per-block buffer before being written to a flate compressor. One
// operation compresses a batch of 4 blocks of 8–32 KiB.
package main

import (
	"bytes"
	"compress/flate"
	"flag"

	"github.com/anicoll/alloy/bench/internal/measure"
)

const batch = 4

func compress(w *flate.Writer, out *bytes.Buffer, blocks [][]byte) {
	var alloyReuseStorage []byte
	for _, blk := range blocks {
		alloyReuseN := len(blk)
		var buf []byte
		if alloyReuseN >= 0 && alloyReuseN <= alloyReuseMaxRetain {
			if alloyReuseStorage == nil || cap(alloyReuseStorage) < int(alloyReuseN) {
				alloyReuseStorage = make([]byte, alloyReuseN)
			}
			buf = alloyReuseStorage[:alloyReuseN:alloyReuseN]
		} else {
			buf = make([]byte, alloyReuseN)
		}

		copy(buf, blk)
		if _, err := w.Write(buf); err != nil {
			panic(err)
		}
	}
	if err := w.Flush(); err != nil {
		panic(err)
	}
	measure.Mix(uint64(out.Len()))
	out.Reset()
}

func compressHand(w *flate.Writer, out *bytes.Buffer, blocks [][]byte) {
	var storage []byte
	for _, blk := range blocks {
		if cap(storage) < len(blk) {
			storage = make([]byte, len(blk))
		}
		buf := storage[:len(blk)]

		copy(buf, blk)
		if _, err := w.Write(buf); err != nil {
			panic(err)
		}
	}
	if err := w.Flush(); err != nil {
		panic(err)
	}
	measure.Mix(uint64(out.Len()))
	out.Reset()
}

func buildBlocks(n int, seed int64) [][]byte {
	r := measure.NewRand(seed)
	words := [][]byte{[]byte("alloy "), []byte("buffer "), []byte("lifetime "), []byte("region "), []byte("owner "), []byte("heap ")}
	blocks := make([][]byte, n)
	for i := range blocks {
		size := 8192 + int(r.Next()%24576)
		b := make([]byte, 0, size)
		for len(b) < size {
			b = append(b, words[r.Next()%uint64(len(words))]...)
			if r.Next()%7 == 0 {
				b = append(b, byte(r.Next()))
			}
		}
		blocks[i] = b[:size]
	}
	return blocks
}

func main() {
	f := measure.Register()
	flag.Parse()
	run := compress
	switch f.Mode {
	case "stock":
	case "hand-reuse":
		run = compressHand
	default:
		panic("unknown mode " + f.Mode)
	}
	var out bytes.Buffer
	w, err := flate.NewWriter(&out, flate.BestSpeed)
	if err != nil {
		panic(err)
	}
	blocks := buildBlocks(64, f.Seed)
	measure.Run("compress", f, func(i int) {
		start := (i * batch) % (len(blocks) - batch)
		run(w, &out, blocks[start:start+batch])
	})
}

// alloyReuseMaxRetain bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain = 1048576

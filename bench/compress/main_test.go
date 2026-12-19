package main

import (
	"bytes"
	"compress/flate"
	"testing"

	"github.com/anicoll/alloy/bench/internal/measure"
)

func TestModesAgree(t *testing.T) {
	blocks := buildBlocks(8, 2)
	run := func(f func(*flate.Writer, *bytes.Buffer, [][]byte)) uint64 {
		var out bytes.Buffer
		w, _ := flate.NewWriter(&out, flate.BestSpeed)
		measure.Reset()
		f(w, &out, blocks[:4])
		return measure.Sum()
	}
	if a, b := run(compress), run(compressHand); a == 0 || a != b {
		t.Fatalf("checksums differ: %d vs %d", a, b)
	}
}

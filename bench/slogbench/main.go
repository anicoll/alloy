// Command slogbench is the logging workload (issue #45 §8): structured log
// records formatted by log/slog's text handler. Interface boxing of
// attribute values and formatting buffers are allocated inside the standard
// library; the application code only calls Info. Stock mode only.
package main

import (
	"flag"
	"io"
	"log/slog"

	"github.com/anicoll/alloy/bench/internal/measure"
)

func main() {
	f := measure.Register()
	flag.Parse()
	if f.Mode != "stock" {
		panic("slogbench has no hand-reuse variant: its allocations are inside log/slog")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := measure.NewRand(f.Seed)
	measure.Run("slogbench", f, func(int) {
		for i := 0; i < 64; i++ {
			n := int(r.Next() % 1000)
			log.Info("request handled", "id", n, "route", "/api/items", "latency_ms", float64(n)/7, "ok", n%3 != 0)
		}
		measure.Mix(uint64(r.Next()))
	})
}

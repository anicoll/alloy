package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func main() {
	var (
		start   = flag.Int64("seed", 1, "first seed")
		count   = flag.Int("n", 20, "programs to try")
		funcs   = flag.Int("funcs", 8, "functions per program")
		mutants = flag.Int("mutants", 6, "mutated copies of each program")
		jobs    = flag.Int("j", 2, "programs at a time")
		limit   = flag.Duration("time", 9*time.Minute, "stop starting programs after this long")
		keep    = flag.String("keep", "", "directory for failures (default a new temporary one)")
		seeds   = flag.Int("sched", 0, "also run each program under this many ALLOY_SCHED_SEED schedules")
		tsan    = flag.Bool("tsan", false, "also run under the thread sanitizer")
	)
	flag.Parse()
	if *keep == "" {
		d, err := os.MkdirTemp("", "ownfuzz-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		*keep = d
	}
	began := time.Now()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var total Stats
	next := 0
	for j := 0; j < *jobs; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= *count || time.Since(began) > *limit {
					return
				}
				seed := *start + int64(i)
				dir := filepath.Join(*keep, fmt.Sprintf("s%d", seed))
				st, fails := Try(seed, *funcs, *mutants, dir, *tsan, *seeds)
				mu.Lock()
				total.add(st)
				for _, f := range fails {
					fmt.Printf("seed %d: %s\n", seed, f)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	fmt.Printf("total: seeds %d..%d: %d programs (%d functions), %d mutants (%d accepted, %d rejected), %d failures, %v; kept in %s\n",
		*start, *start+int64(total.Programs)-1, total.Programs, total.Programs**funcs, total.Accepted+total.Rejected, total.Accepted, total.Rejected, total.Failures, time.Since(began).Round(time.Second), *keep)
	if total.Failures > 0 {
		os.Exit(1)
	}
}

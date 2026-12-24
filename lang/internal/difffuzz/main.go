package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func main() {
	var (
		start  = flag.Int64("seed", 1, "first seed")
		count  = flag.Int("n", 20, "programs to try")
		units  = flag.Int("units", 12, "functions per program")
		jobs   = flag.Int("j", 2, "programs at a time")
		limit  = flag.Duration("time", 9*time.Minute, "stop starting programs after this long")
		shrink = flag.Int("shrink", 250, "builds spent on shrinking a failure; 0 for none")
		keep   = flag.String("keep", "", "directory for failures (default a new temporary one)")
		cpu    = flag.String("cpu", "baseline", "-cpu of alloyc; native may fuse multiply-adds, unlike Go")
		nomir  = flag.Bool("nomir", false, "also build with --no-mir-opt")
		quiet  = flag.Bool("q", false, "print only failures and the total")
	)
	flag.Parse()
	if abs, err := filepath.Abs(*keep); err == nil && *keep != "" {
		*keep = abs // go build takes a relative file name for a package
	}
	if *keep == "" {
		d, err := os.MkdirTemp("", "difffuzz-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		*keep = d
	}
	cfg := Config{Opts: []int{0, 3}, NoMIROpt: *nomir, CPU: *cpu}
	began := time.Now()
	var mu sync.Mutex
	var wg sync.WaitGroup
	next, done, failed := 0, 0, 0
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
				f, where := try(seed, *units, cfg, *keep, *shrink)
				mu.Lock()
				done++
				if f != nil {
					failed++
					d := f.Detail
					if len(d) > 1500 {
						d = d[:1500]
					}
					fmt.Printf("seed %d: %s in %s\n%s\n", seed, f.Class, where, strings.TrimSpace(d))
				}
				if !*quiet && done%50 == 0 {
					fmt.Printf("%d done, %d failed, %v\n", done, failed, time.Since(began).Round(time.Second))
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	fmt.Printf("total: %d programs (seeds %d..), %d failed, %v; kept in %s\n", done, *start, failed, time.Since(began).Round(time.Second), *keep)
	if failed > 0 {
		os.Exit(1)
	}
}

// try compares one program and keeps it, shrunk, if it fails.
func try(seed int64, units int, cfg Config, keep string, shrink int) (f *Failure, where string) {
	defer func() {
		if r := recover(); r != nil {
			f = &Failure{"generator", fmt.Sprint(r)}
		}
	}()
	dir := filepath.Join(keep, fmt.Sprintf("s%d", seed))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return &Failure{"setup", err.Error()}, dir
	}
	p := Generate(seed, units)
	f = Compare(p, dir, cfg)
	if f == nil {
		os.RemoveAll(dir)
		return nil, ""
	}
	if shrink > 0 && f.Class != "go-rejects" {
		Shrink(p, dir, cfg, f.Class, shrink)
		if g := Compare(p, dir, cfg); g != nil {
			f = g
		}
	}
	os.WriteFile(filepath.Join(dir, "report"), []byte(f.Class+"\n"+f.Detail+"\n"), 0o644)
	return f, dir
}

// Command jsonparse is a deterministic synthetic workload representing
// nested allocations returned as a tree (issue #9 §5). The stock mode
// unmarshals into a fresh document per operation; the hand-reuse mode
// reuses the input buffer and result document. Both must produce the
// same checksum.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"
)

type author struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

type comment struct {
	Author string `json:"author"`
	Score  int    `json:"score"`
	Text   string `json:"text"`
}

type post struct {
	ID       int               `json:"id"`
	Title    string            `json:"title"`
	Tags     []string          `json:"tags"`
	Author   author            `json:"author"`
	Comments []comment         `json:"comments"`
	Metadata map[string]string `json:"metadata"`
}

func buildInput(comments int) []byte {
	p := post{
		ID:    4812,
		Title: "bounded ownership profiles",
		Tags:  []string{"ownership", "goroutines", "channels"},
		Author: author{
			Name: "alloy",
			Tags: []string{"compiler", "runtime"},
		},
		Metadata: map[string]string{"lane": "holdout-v1", "kind": "jsonparse"},
	}
	for i := 0; i < comments; i++ {
		p.Comments = append(p.Comments, comment{
			Author: fmt.Sprintf("user-%d", i%17),
			Score:  i,
			Text:   "deterministic synthetic comment payload",
		})
	}
	data, err := json.Marshal(p)
	if err != nil {
		panic(err)
	}
	return data
}

func checksum(p *post) int {
	total := p.ID + len(p.Title) + len(p.Author.Name)
	for _, s := range p.Tags {
		total += len(s)
	}
	for _, s := range p.Author.Tags {
		total += len(s)
	}
	for _, c := range p.Comments {
		total += c.Score + len(c.Author) + len(c.Text)
	}
	for k, v := range p.Metadata {
		total += len(k) + len(v)
	}
	return total
}

func runStock(n int, input []byte) int {
	total := 0
	for i := 0; i < n; i++ {
		var p post
		if err := json.Unmarshal(input, &p); err != nil {
			panic(err)
		}
		total += checksum(&p)
	}
	return total
}

func runHandReuse(n int, input []byte) int {
	scratch := make([]byte, 0, len(input))
	var reused post
	total := 0
	for i := 0; i < n; i++ {
		scratch = append(scratch[:0], input...)
		if err := json.Unmarshal(scratch, &reused); err != nil {
			panic(err)
		}
		total += checksum(&reused)
	}
	return total
}

func report(name string, n int, fn func() int) {
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	start := time.Now()
	got := fn()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&m1)
	fmt.Printf("%-12s n=%d  %v  %.0f ops/s  checksum=%d  heapAlloc=%dB allocs/op=%.1f bytes/op=%.1f\n",
		name, n, elapsed.Round(time.Microsecond), float64(n)/elapsed.Seconds(), got,
		m1.HeapAlloc, float64(m1.Mallocs-m0.Mallocs)/float64(n),
		float64(m1.TotalAlloc-m0.TotalAlloc)/float64(n))
}

func main() {
	n := flag.Int("n", 20000, "operations per mode")
	comments := flag.Int("comments", 50, "comments in the synthetic document")
	mode := flag.String("mode", "both", "stock, hand-reuse, or both")
	flag.Parse()

	input := buildInput(*comments)
	fmt.Printf("workload=jsonparse go=%s gomaxprocs=%d gogc=%s comments=%d inputBytes=%d\n",
		runtime.Version(), runtime.GOMAXPROCS(0), envOr("GOGC", "default"), *comments, len(input))
	switch *mode {
	case "stock":
		report("stock", *n, func() int { return runStock(*n, input) })
	case "hand-reuse":
		report("hand-reuse", *n, func() int { return runHandReuse(*n, input) })
	case "both":
		report("stock", *n, func() int { return runStock(*n, input) })
		report("hand-reuse", *n, func() int { return runHandReuse(*n, input) })
	default:
		panic("invalid -mode")
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

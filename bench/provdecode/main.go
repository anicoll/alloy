// Command provdecode produces the two inputs `golife provenance -profile`
// joins (issue #77): an exact allocation profile of repeated decodes, and
// an ownership walk of the last decoded value. The document shape is the
// frozen jsonparse holdout's (bench/jsonparse, not modified); the other
// shapes isolate one mechanism each.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"

	"github.com/anicoll/alloy/pkg/ownership"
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

type flatInts struct {
	Values []int `json:"values"`
}

type optional struct {
	Name  *string  `json:"name"`
	Score *int     `json:"score"`
	Tags  []string `json:"tags"`
}

func buildPost(comments int) []byte {
	p := post{ID: 4812, Title: "bounded ownership profiles", Tags: []string{"ownership", "goroutines", "channels"},
		Author: author{Name: "alloy", Tags: []string{"compiler", "runtime"}}, Metadata: map[string]string{"lane": "holdout-v1", "kind": "jsonparse"}}
	for i := 0; i < comments; i++ {
		p.Comments = append(p.Comments, comment{Author: fmt.Sprintf("user-%d", i%17), Score: i, Text: "deterministic synthetic comment payload"})
	}
	b, _ := json.Marshal(p)
	return b
}

func main() {
	shape := flag.String("shape", "post", "post (jsonparse holdout shape), ints, optional or populated")
	comments := flag.Int("comments", 50, "comments in the post shape")
	ops := flag.Int("ops", 2000, "decodes")
	memprofile := flag.String("memprofile", "", "write an exact allocation profile")
	own := flag.String("ownership-out", "", "write the ownership walk of the last decoded value as JSON")
	flag.Parse()

	var run func() any
	switch *shape {
	case "post":
		data := buildPost(*comments)
		run = func() any { return decodePost(data) }
	case "populated":
		// Decoding into a value that already holds a result: the slice
		// keeps its backing array across decodes.
		data := buildPost(*comments)
		var p post
		run = func() any { decodeInto(data, &p); return &p }
	case "ints":
		data, _ := json.Marshal(flatInts{Values: make([]int, 500)})
		run = func() any { return decodeInts(data) }
	case "optional":
		data := []byte(`{"name":"a name","score":7,"tags":null}`)
		run = func() any { return decodeOptional(data) }
	default:
		fmt.Fprintln(os.Stderr, "unknown shape", *shape)
		os.Exit(2)
	}
	if *memprofile != "" {
		runtime.MemProfileRate = 1
	}
	var last any
	runtime.GC()
	for i := 0; i < *ops; i++ {
		last = run()
	}
	runtime.GC()
	if *memprofile != "" {
		f, err := os.Create(*memprofile)
		must(err)
		must(pprof.Lookup("allocs").WriteTo(f, 0))
		f.Close()
	}
	if *own != "" {
		b, err := json.MarshalIndent(map[string]any{"ops": *ops, "go_version": runtime.Version(), "tree": ownership.Measure(last)}, "", " ")
		must(err)
		must(os.WriteFile(*own, b, 0o644))
	}
}

func decodePost(data []byte) *post {
	var p post
	must(json.Unmarshal(data, &p))
	return &p
}

func decodeInto(data []byte, p *post) { must(json.Unmarshal(data, p)) }

func decodeInts(data []byte) *flatInts {
	var v flatInts
	must(json.Unmarshal(data, &v))
	return &v
}

func decodeOptional(data []byte) *optional {
	var v optional
	must(json.Unmarshal(data, &v))
	return &v
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

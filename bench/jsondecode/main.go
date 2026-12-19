// Command jsondecode is the JSON-decoding workload (issue #45 §8): nested
// structures returned from encoding/json into a fresh document per
// operation. The decoder's reflection, scratch buffers and result trees are
// allocated inside the standard library. Stock mode only; the older
// bench/jsonparse holdout uses a different harness and is left untouched.
package main

import (
	"encoding/json"
	"flag"
	"fmt"

	"github.com/anicoll/alloy/bench/internal/measure"
)

type comment struct {
	Author string `json:"author"`
	Score  int    `json:"score"`
	Text   string `json:"text"`
}

type post struct {
	ID       int               `json:"id"`
	Title    string            `json:"title"`
	Tags     []string          `json:"tags"`
	Comments []comment         `json:"comments"`
	Metadata map[string]string `json:"metadata"`
}

func main() {
	f := measure.Register()
	flag.Parse()
	if f.Mode != "stock" {
		panic("jsondecode has no hand-reuse variant: its allocations are inside encoding/json")
	}
	r := measure.NewRand(f.Seed)
	p := post{ID: int(r.Next() % 1000), Title: "bounded ownership", Tags: []string{"a", "b", "c"}, Metadata: map[string]string{"lane": "eval", "kind": "jsondecode"}}
	for i := 0; i < 50; i++ {
		p.Comments = append(p.Comments, comment{Author: fmt.Sprintf("user-%d", i%17), Score: i, Text: "deterministic payload"})
	}
	data, err := json.Marshal(p)
	if err != nil {
		panic(err)
	}
	measure.Run("jsondecode", f, func(int) {
		var q post
		if err := json.Unmarshal(data, &q); err != nil {
			panic(err)
		}
		measure.Mix(uint64(q.ID + len(q.Comments)))
	})
}

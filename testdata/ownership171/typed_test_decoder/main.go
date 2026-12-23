// The test file gives a field of rec a method UnmarshalJSON, which the decoder
// then calls with a pointer into the record.
package main

import (
	"encoding/json"
	"fmt"
)

type label struct{ Text string }

type rec struct {
	Label label
	N     int
}

func run(docs []string) (total int) {
	for _, d := range docs {
		r := &rec{}
		if err := json.Unmarshal([]byte(d), r); err != nil {
			panic(err)
		}
		total = total*3 + len(r.Label.Text) + r.N
	}
	return total
}

func main() { fmt.Println(run([]string{`{"Label":{"Text":"aa"},"N":1}`, `{"Label":{"Text":"b"}}`})) }

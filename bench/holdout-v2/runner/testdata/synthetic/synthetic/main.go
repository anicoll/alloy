// Command synthetic is not a holdout workload: it exists to test the runner.
package main

import (
	"io"
	"os"

	"holdoutv2/harness"
)

type work struct{ in [][]byte }

func (w work) Inputs() int { return len(w.in) }

var sum byte

func consume(b []byte) {
	for _, c := range b {
		sum += c
	}
}

// process has the per-item temporary buffer that reuse rewrites.
func process(items [][]byte) {
	for _, item := range items {
		buffer := make([]byte, len(item))

		copy(buffer, item)
		consume(buffer)
	}
}

func (w work) Op(i int, out io.Writer) error {
	sum = 0
	process(w.in[i:])
	_, err := out.Write([]byte{sum})
	return err
}

var spec = harness.Spec{Name: "synthetic", Data: "testdata/input.txt", Ops: 2000, Warmup: 10,
	Load: func(_, data string) (harness.Workload, error) {
		b, err := os.ReadFile(data)
		if err != nil {
			return nil, err
		}
		return work{in: [][]byte{b, b[:1]}}, nil
	}}

func main() { harness.Main(spec) }

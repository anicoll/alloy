package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestMedian(t *testing.T) {
	if got := median([]float64{3, 1, 2}); got != 2 {
		t.Fatalf("odd median = %v", got)
	}
	if got := median([]float64{4, 1, 2, 3}); got != 2.5 {
		t.Fatalf("even median = %v", got)
	}
}

// PERF-002: the reported interval is a t interval on log ratios.
func TestReportUsesTInterval(t *testing.T) {
	by := []run{
		{Pair: 0, Config: "a", Metrics: map[string]float64{"cpu_ns_per_op": 1}},
		{Pair: 0, Config: "b", Metrics: map[string]float64{"cpu_ns_per_op": 1}},
		{Pair: 1, Config: "a", Metrics: map[string]float64{"cpu_ns_per_op": 2}},
		{Pair: 1, Config: "b", Metrics: map[string]float64{"cpu_ns_per_op": 4}},
		{Pair: 2, Config: "a", Metrics: map[string]float64{"cpu_ns_per_op": 3}},
		{Pair: 2, Config: "b", Metrics: map[string]float64{"cpu_ns_per_op": 12}},
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	report(configs{{Name: "a"}, {Name: "b"}}, by, 3, environment{})
	os.Stdout = old
	w.Close()
	out, _ := io.ReadAll(r)
	// Ratios 1, 2, 4: 2*exp(∓4.302653*ln2/sqrt(3)).
	for _, want := range []string{"| 2.000 | [0.357, 11.190] |", "below the 20"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}

func TestConfigFlag(t *testing.T) {
	var c configs
	if err := c.Set("stock=./a -n=1"); err != nil || len(c) != 1 || c[0].Name != "stock" || len(c[0].Argv) != 2 {
		t.Fatalf("bad parse: %v %+v", err, c)
	}
	if err := c.Set("bad"); err == nil {
		t.Fatal("expected an error for a config without a command")
	}
}

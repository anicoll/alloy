package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

type manifest struct {
	Workloads []struct {
		Name     string `json:"name"`
		Ops      int    `json:"ops"`
		Warmup   int    `json:"warmup"`
		Checksum string `json:"expected_checksum"`
		Datasets []struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		} `json:"datasets"`
	} `json:"workloads"`
}

// TestPinned checks a workload against ../manifest.json: run parameters,
// dataset hashes and the output checksum of every given mode.
func TestPinned(t *testing.T, s Spec, modes ...string) {
	t.Helper()
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, w := range m.Workloads {
		if w.Name != s.Name {
			continue
		}
		if w.Ops != s.Ops || w.Warmup != s.Warmup {
			t.Errorf("ops/warmup: manifest %d/%d, runner %d/%d", w.Ops, w.Warmup, s.Ops, s.Warmup)
		}
		if len(w.Datasets) == 0 {
			t.Fatal("no datasets in manifest")
		}
		for _, d := range w.Datasets {
			b, err := os.ReadFile(d.Path)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(b)
			if got := hex.EncodeToString(sum[:]); got != d.SHA256 {
				t.Errorf("%s: sha256 %s, manifest %s", d.Path, got, d.SHA256)
			}
		}
		for _, mode := range modes {
			// Two passes over the inputs, so state reuse is exercised.
			probe, err := s.Load(mode, s.Data)
			if err != nil {
				t.Fatal(err)
			}
			r, err := Run(s, mode, s.Data, 2*probe.Inputs()+1, probe.Inputs())
			if err != nil {
				t.Fatal(err)
			}
			if r.Checksum != w.Checksum {
				t.Errorf("%s checksum %s, want %s", mode, r.Checksum, w.Checksum)
			}
		}
		return
	}
	t.Fatalf("workload %q not in manifest", s.Name)
}

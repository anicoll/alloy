package compare

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

// fixtures lists the development programs: every fixture module, and every
// fixture package that belongs to this repository's own module. The holdout workloads live under
// bench/ and are never read; challenge172 belongs to the independent
// evaluation stream and must not influence this one.
// Without ALLOY_OWNERSHIP_ALL=1 only the retention fixtures are returned: all
// of them take about two minutes.
func fixtures(t *testing.T) []string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		t.Fatal(err)
	}
	modules, packages := map[string]bool{}, map[string]bool{}
	bases := []string{"testdata/research120", "testdata/ownership171", "testdata/slot_reuse"}
	if os.Getenv("ALLOY_OWNERSHIP_ALL") == "1" {
		bases = []string{"testdata", "internal/reuse/testdata"}
	}
	for _, base := range bases {
		err := filepath.WalkDir(filepath.Join(root, base), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "challenge172" {
				return filepath.SkipDir
			}
			switch dir := filepath.Dir(p); {
			case d.Name() == "go.mod":
				modules[dir] = true
			case filepath.Ext(p) == ".go" && !strings.HasSuffix(p, "_test.go"):
				packages[dir] = true
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	out := slices.Collect(maps.Keys(modules))
	for dir := range packages {
		own := dir
		for own != root && !modules[own] {
			own = filepath.Dir(own)
		}
		if own == root {
			out = append(out, dir)
		}
	}
	sort.Strings(out)
	return out
}

// TestDisagreements prints the allocations on which the engines differ:
//
//	ALLOY_OWNERSHIP_ALL=1 go test ./internal/ownership/compare -run TestDisagreements -v
//
// ALLOY_OWNERSHIP_OUT names a file for all rows as JSON lines, or, when it
// ends in .txt, for the differing rows as text. The test fails only when a
// fixture cannot be compared: which rows differ is the measurement, not a
// requirement.
func TestDisagreements(t *testing.T) {
	type result struct {
		name string
		rows []*Row
		err  error
	}
	var (
		mu      sync.Mutex
		results []result
		wg      sync.WaitGroup
		sem     = make(chan struct{}, 2)
	)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range fixtures(t) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			name, _ := filepath.Rel(root, dir)
			r := result{name: name}
			pattern := "./..."
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
				pattern = "."
			}
			prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{pattern}})
			if err != nil {
				r.err = err
			} else {
				r.rows, r.err = Compare(prog)
				for _, row := range r.rows {
					row.ID = row.ID.RelativeTo(root)
				}
			}
			mu.Lock()
			results = append(results, r)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(results, func(i, j int) bool { return results[i].name < results[j].name })

	var all strings.Builder
	total, differ, rewritten, unsafe, overlap := 0, 0, 0, 0, 0
	for _, r := range results {
		if r.err != nil {
			t.Errorf("NOT COMPARED %s: %s", r.name, strings.SplitN(r.err.Error(), "\n", 2)[0])
			continue
		}
		for _, row := range r.rows {
			total++
			data, err := json.Marshal(struct {
				Fixture string `json:"fixture"`
				*Row
				Differs bool `json:"differs"`
				Unsafe  bool `json:"unsafe"`
			}{r.name, row, row.Differs(), row.Unsafe()})
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case !strings.HasSuffix(os.Getenv("ALLOY_OWNERSHIP_OUT"), ".txt"):
				fmt.Fprintf(&all, "%s\n", data)
			case row.Differs():
				fmt.Fprintf(&all, "%s\n", row)
			}
			if len(row.Rewritten) > 0 {
				rewritten++
			}
			if row.ReleasesOverlap {
				overlap++
				t.Logf("RELEASES OVERLAP %s", row.ID)
			}
			if row.Unsafe() {
				unsafe++
				t.Logf("UNSAFE DIRECTION %s", row)
			}
			if row.Differs() {
				differ++
			}
		}
	}
	t.Logf("%d allocations, %d with differing engines, %d rewritten, %d rewritten against a blocker, %d with overlapping releases", total, differ, rewritten, unsafe, overlap)
	if total == 0 {
		t.Fatal("nothing was compared")
	}
	if p := os.Getenv("ALLOY_OWNERSHIP_OUT"); p != "" {
		if err := os.WriteFile(p, []byte(all.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestHolderTraceSeesSlotPublication pins what the design in
// docs/research/171/design.md relies on: the existing deep trace, started at
// the addresses of a slot container, reports every route by which an old slot
// value stays reachable in these programs, and nothing for a container that
// is only read. It says nothing about what slotgen decides.
func TestHolderTraceSeesSlotPublication(t *testing.T) {
	for _, tc := range []struct {
		fixture string
		clean   bool
	}{
		{"ownership171/slot_elemaddr_store", false},
		{"ownership171/slot_elemaddr_arg", false},
		{"ownership171/slot_convert", false},
		{"ownership171/slot_global_addr", false},
		{"ownership171/slot_global_copy", false},
		{"research120/slot_fieldaddr", false},
		{"native_slots/clean_replace", true},
	} {
		dir, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", tc.fixture))
		if err != nil {
			t.Fatal(err)
		}
		prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
		if err != nil {
			t.Fatal(err)
		}
		rows, err := Compare(prog)
		if err != nil {
			t.Fatal(err)
		}
		seen := false
		for _, r := range rows {
			for _, o := range r.Opinions {
				if o.Engine != EngineHolder {
					continue
				}
				seen = true
				if o.OK != tc.clean {
					t.Errorf("%s: holder trace at %s: %v", tc.fixture, r.ID.Position(), o.Codes)
				}
			}
		}
		if !seen {
			t.Errorf("%s: no slot store was compared", tc.fixture)
		}
	}
}

// Open world: when only the library package is loaded, a method nothing in it
// calls still reaches the slots.
func TestHolderTraceSeesUnanalysedAccessor(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", "ownership171", "slot_open_world"))
	if err != nil {
		t.Fatal(err)
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"./lib"}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Compare(prog)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		for _, o := range r.Opinions {
			if o.Engine == EngineHolder && slices.Contains(o.Codes, "accessor_not_analysed") {
				return
			}
		}
	}
	t.Errorf("the accessor Get was not reported: %v", rows)
}

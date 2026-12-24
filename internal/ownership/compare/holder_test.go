package compare

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/slotgen"
)

// fixtures lists the development programs: every fixture module, and every
// fixture package that belongs to this repository's own module. The holdout workloads live under
// bench/ and are never read; challenge172 belongs to the independent
// evaluation stream and must not influence this one. reclamation128_attack is
// left out because it has no Go package to load: its programs are .go.txt files,
// which internal/coverage copies and renames.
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
			if d.IsDir() && (d.Name() == "challenge172" || d.Name() == "reclamation128_attack") {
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

// holderCodes returns, for each store into a slot that the patterns of dir have,
// the codes of the facts about the container it writes to.
func holderCodes(t *testing.T, fixture, pattern string) map[string][]string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{pattern}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := analysis.Build(prog)
	set := ownership.New(ctx)
	out := map[string][]string{}
	for _, s := range slotgen.AnalyseWith(ctx, "test").Sites {
		if s.Op != "replace" || ownership.Stored(s.Store) == nil {
			continue
		}
		out[s.Position] = nil
		for _, f := range set.Holder(s.Store).List() {
			out[s.Position] = append(out[s.Position], f.Code)
		}
	}
	if len(out) == 0 {
		t.Errorf("%s: no slot store was compared", fixture)
	}
	return out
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
		for at, codes := range holderCodes(t, tc.fixture, ".") {
			if (len(codes) == 0) != tc.clean {
				t.Errorf("%s: holder trace at %s: %v", tc.fixture, at, codes)
			}
		}
	}
}

// Open world: when only the library package is loaded, a method nothing in it
// calls still reaches the slots.
func TestHolderTraceSeesUnanalysedAccessor(t *testing.T) {
	rows := holderCodes(t, "ownership171/slot_open_world", "./lib")
	for _, codes := range rows {
		if slices.Contains(codes, "accessor_not_analysed") {
			return
		}
	}
	t.Errorf("the accessor Get was not reported: %v", rows)
}

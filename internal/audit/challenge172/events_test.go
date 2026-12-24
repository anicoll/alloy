package challenge172

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const discrepancyDir = "../../../docs/research/172/discrepancies"

// Each discrepancy whose rewrite runs has its events on record: the storage that
// the stock program and the rewritten one get, keep and read. This makes them
// again from the recorded diff and compares. ALLOY_CHALLENGE_EVENTS=write writes
// events.txt instead. An ordinary run looks at two reports, the wide mode at all.
func TestDiscrepancyEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	specs, err := LoadEventSpecs(filepath.Join(discrepancyDir, "events.json"))
	if err != nil {
		t.Fatal(err)
	}
	write := os.Getenv("ALLOY_CHALLENGE_EVENTS") == "write"
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range specs {
		if !write && !everyProgram() && s.Report != "B172-19" && s.Report != "B172-20" {
			continue
		}
		t.Run(s.Report, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(repo, "docs/research/172/discrepancies", s.Report)
			stock, rewritten, err := s.Events(repo, t.TempDir(), filepath.Join(dir, "generated.diff"))
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Check(stock, rewritten); err != nil {
				t.Errorf("%v\nstock:\n%srewritten:\n%s", err, stock, rewritten)
			}
			text := "stock\n" + stock + "\nrewritten\n" + rewritten
			path := filepath.Join(dir, "events.txt")
			if write {
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != text {
				t.Errorf("the events differ from %s:\n%s", path, text)
			}
		})
	}
}

// Check that the events show what the report says, in the rewritten program
// only.
func TestEventsAreHeldAgainstTheReport(t *testing.T) {
	const fresh = " 1 new  b at x.go:3: storage #1, len 2, bytes \"\\x00\\x00\"\n"
	const stale = " 2 read k at x.go:9: storage #1, len 2, bytes \"bb\", MADE AGAIN WHILE KEPT by event 2\n"
	for _, tc := range []struct {
		shows, stock, rewritten string
		ok                      bool
	}{
		{"", fresh, fresh + stale, true},
		{"", fresh, fresh, false},
		{"", fresh + stale, fresh + stale, false},
		{"", "", stale, false},
		{"nothing", fresh, fresh, true},
		{"nothing", fresh, fresh + stale, false},
		{"old contents", fresh, strings.Replace(fresh, `\x00\x00`, `\x01\x01`, 1), true},
		{"old contents", fresh, fresh, false},
		{"another length", fresh, strings.Replace(fresh, "len 2", "len 0", 1), true},
		{"another length", fresh, "", false},
		{"typo", fresh, fresh + stale, false},
	} {
		if err := (EventSpec{Shows: tc.shows}).Check(tc.stock, tc.rewritten); (err == nil) != tc.ok {
			t.Errorf("%q, %q, %q: %v", tc.shows, tc.stock, tc.rewritten, err)
		}
	}
}

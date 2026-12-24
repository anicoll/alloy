package challenge172

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// nativeEvents are the reports whose events.txt is a run of the native mode, with
// what it shows. noEvents have none, and noPlan has no plan either; each report
// says why.
var (
	nativeEvents = map[string]string{
		"B172-3":  "code: use_after_free",
		"B172-4":  "code: unknown_access",
		"B172-26": "code: double_release",
		"B172-27": "identity propagation through call result assigned to first not tracked",
		"F120-4":  "excluded from validated coverage",
	}
	noEvents = []string{"B172-14", "B172-17", "B172-18", "B172-22"}
	noPlan   = []string{"B172-22"}
)

var nativeHead = regexp.MustCompile(`^# cd (\S+) && golife run -shadow=native (?:\S+ )+\./(\S+), at [0-9a-f]{7}\n`)

// evidence reads the plan.json and the events of every report below dir and
// says what is missing or does not fit.
func evidence(repo, dir string, specs []EventSpec) []string {
	var out []string
	bad := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	dirs, err := os.ReadDir(dir)
	if err != nil {
		return []string{err.Error()}
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		id := d.Name()
		if !d.IsDir() {
			continue
		}
		seen[id] = true
		if data, err := os.ReadFile(filepath.Join(dir, id, "plan.json")); err != nil {
			if !slices.Contains(noPlan, id) {
				bad("%s has no plan: %v", id, err)
			}
		} else if err := checkPlan(repo, data); err != nil {
			bad("%s/plan.json: %v", id, err)
		}
		inSpecs := slices.ContainsFunc(specs, func(s EventSpec) bool { return s.Report == id })
		shows, native := nativeEvents[id]
		if n := btoi(inSpecs) + btoi(native) + btoi(slices.Contains(noEvents, id)); n != 1 {
			bad("%s is in %d of events.json, nativeEvents and noEvents, want one", id, n)
		}
		data, err := os.ReadFile(filepath.Join(dir, id, "events.txt"))
		if (err != nil) != slices.Contains(noEvents, id) {
			bad("%s: events.txt: %v", id, err)
		}
		if !native || err != nil {
			continue
		}
		text := string(data)
		if m := nativeHead.FindStringSubmatch(text); m == nil {
			bad("%s/events.txt does not begin with the command", id)
		} else if _, err := os.Stat(filepath.Join(repo, m[1], m[2])); err != nil {
			bad("%s/events.txt: %v", id, err)
		}
		for _, want := range []string{shows, " alloc 1 main.go:", " release "} {
			if !strings.Contains(text, want) {
				bad("%s/events.txt does not have %q", id, want)
			}
		}
	}
	for _, s := range specs {
		if !seen[s.Report] {
			bad("events.json has %s, which is no report", s.Report)
		}
	}
	return out
}

func btoi(b bool) int { return map[bool]int{true: 1}[b] }

// checkPlan wants the command, the revision and at least one plan or site, each
// at a line of a file that is there.
func checkPlan(repo string, data []byte) error {
	var p struct {
		Revision, Command, Directory string
		Plans                        []struct{ Allocation struct{ Position string } }
		Sites                        []struct{ Position string }
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if len(p.Revision) != 40 || !strings.HasPrefix(p.Command, "golife ") {
		return fmt.Errorf("revision %q, command %q", p.Revision, p.Command)
	}
	var at []string
	for _, x := range p.Plans {
		at = append(at, x.Allocation.Position)
	}
	for _, x := range p.Sites {
		at = append(at, x.Position)
	}
	if len(at) == 0 {
		return errors.New("no plan and no site")
	}
	for _, pos := range at {
		file, line, _, err := splitSite(pos)
		if err != nil {
			return err
		}
		src, err := os.ReadFile(filepath.Join(repo, p.Directory, file))
		if err != nil {
			return err
		}
		if strings.Count(string(src), "\n") < line {
			return fmt.Errorf("%s is after the end of the file", pos)
		}
	}
	return nil
}

// Every report has the evidence that the table of the documentation promises. A
// report that is dropped from events.json is noticed, and so is a plan or a
// recorded native run that is missing or empty.
func TestDiscrepancyEvidenceIsRead(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "docs/research/172/discrepancies")
	specs, err := LoadEventSpecs(filepath.Join(dir, "events.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range evidence(repo, dir, specs) {
		t.Error(m)
	}
	for i, s := range specs {
		if got := evidence(repo, dir, slices.Delete(slices.Clone(specs), i, i+1)); len(got) != 1 || !strings.HasPrefix(got[0], s.Report+" ") {
			t.Errorf("without %s in events.json: %q", s.Report, got)
		}
	}
	tmp := t.TempDir()
	if err := os.CopyFS(tmp, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][3]string{
		{"B172-19/plan.json", "", "no plan"}, {"B172-26/plan.json", `"plans": [`, "invalid"}, {"B172-1/plan.json", "main.go:10:9", "no such file"},
		{"B172-3/events.txt", "", "events.txt"}, {"B172-4/events.txt", "unknown_access", "does not have"}, {"B172-27/events.txt", "# cd ", "command"},
	} {
		path := filepath.Join(tmp, tc[0])
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if tc[1] == "" {
			err = os.Remove(path)
		} else {
			err = os.WriteFile(path, bytes.ReplaceAll(data, []byte(tc[1]), []byte("nothing.go:1:1")), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := evidence(repo, tmp, specs); len(got) != 1 || !strings.Contains(got[0], tc[2]) {
			t.Errorf("%s without %q: %q, want one complaint with %q", tc[0], tc[1], got, tc[2])
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

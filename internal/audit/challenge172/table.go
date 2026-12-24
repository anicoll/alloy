package challenge172

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

var strategies = []string{"bytes", "growth", "slots", "typed", "regions"}

// StrategyRow counts programs, not records. Each program is in exactly one of
// the columns from Transformed to Disabled.
type StrategyRow struct {
	Generated int // programs sent to the tools
	Compiled  int // stock and rewritten program were built, ran and could be compared, for every tool
	Eligible  int // some tool said that it rewrites the site

	Transformed, Declined, NotMentioned, Incomplete, Violation, Infra, Disabled int

	Controls, ControlsTransformed int
}

// outcomes orders what a record can say, from least to most serious. A program
// whose records disagree counts under the most serious one, so "transformed"
// means that every tool in every mode transformed it.
var outcomes = []string{Transformed, Declined, Disabled, "not mentioned", Incomplete, "infrastructure failure", Violation}

func outcomeOf(r Record) string {
	switch {
	case r.Verdict == Discrepant: // also a forbidden rewrite without a visible difference
		return Violation
	case r.ExecutionStatus == InfraFail:
		return "infrastructure failure"
	case r.ExecutionStatus == Incomplete && r.Detail == notMentioned:
		return "not mentioned"
	}
	return r.ExecutionStatus
}

// Rows gives one row for each strategy, whether or not it has programs, and
// the programs whose records disagree.
func Rows(recs []Record) (map[string]*StrategyRow, []string) {
	type program struct {
		strategy                               string
		worst                                  int
		seen                                   []string
		built, eligible, control, controlFails bool
	}
	programs := map[string]*program{}
	for _, r := range recs {
		if r.Kind != "rewrite" {
			continue
		}
		key := r.Corpus + "/" + r.Case
		p := programs[key]
		if p == nil {
			p = &program{strategy: r.Strategy, built: true}
			programs[key] = p
		}
		what := outcomeOf(r)
		p.worst = max(p.worst, slices.Index(outcomes, what))
		p.seen = appendNew(p.seen, what)
		p.built = p.built && what != Incomplete && what != "infrastructure failure"
		p.eligible = p.eligible || r.Eligible
		p.control = p.control || r.PositiveControl
		p.controlFails = p.controlFails || r.ExecutionStatus != Transformed || !r.Clean()
	}
	rows := map[string]*StrategyRow{}
	for _, s := range strategies {
		rows[s] = &StrategyRow{}
	}
	var mixed []string
	for _, key := range sortedKeys(programs) {
		p := programs[key]
		t := rows[p.strategy]
		if t == nil {
			t = &StrategyRow{}
			rows[p.strategy] = t
		}
		one := func(n *int, yes bool) {
			if yes {
				*n++
			}
		}
		one(&t.Generated, true)
		one(&t.Compiled, p.built)
		one(&t.Eligible, p.eligible)
		one(&t.Controls, p.control)
		one(&t.ControlsTransformed, p.control && !p.controlFails)
		one(map[string]*int{Transformed: &t.Transformed, Declined: &t.Declined, Disabled: &t.Disabled, "not mentioned": &t.NotMentioned,
			Incomplete: &t.Incomplete, "infrastructure failure": &t.Infra, Violation: &t.Violation}[outcomes[p.worst]], true)
		if len(p.seen) > 1 {
			mixed = append(mixed, key+": "+strings.Join(p.seen, ", "))
		}
	}
	return rows, mixed
}

// StrategyTable prints one row for each strategy.
func StrategyTable(recs []Record) string {
	rows, mixed := Rows(recs)
	state, _ := SlotsState(recs)
	var b strings.Builder
	b.WriteString("| Strategy | generated | compiled | eligible | transformed | declined | not mentioned | incomplete | violation | infrastructure failure | disabled | positive controls transformed |\n")
	b.WriteString("|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|\n")
	names := slices.Clone(strategies)
	for _, s := range sortedKeys(rows) {
		names = appendNew(names, s)
	}
	for _, s := range names {
		t, name, controls := rows[s], s, ""
		if controls = fmt.Sprintf("%d of %d", t.ControlsTransformed, t.Controls); s == "slots" {
			switch {
			case state == slotsDisabled:
				name, controls = "slots (disabled)", controls+", disabled"
			case strings.Contains(state, "UNSAFE"):
				name = "slots (UNSAFE)"
			}
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %s |\n", name, t.Generated, t.Compiled, t.Eligible,
			t.Transformed, t.Declined, t.NotMentioned, t.Incomplete, t.Violation, t.Infra, t.Disabled, controls)
	}
	if len(mixed) > 0 {
		b.WriteString("\nThe records of these programs disagree; each counts once, under its most serious outcome:\n\n- " + strings.Join(mixed, "\n- ") + "\n")
	}
	return b.String()
}

// FaultTable says, for each challenge directory, for how many of the programs
// that must keep their storage a wrong reuse was made and noticed.
func FaultTable(recs []Record) string {
	type count struct{ retain, noticed, missed, control, controlFails, stale, staleNoticed map[string]bool }
	by := map[string]*count{}
	for _, r := range recs {
		c := by[r.Corpus]
		if c == nil {
			c = &count{map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}}
			by[r.Corpus] = c
		}
		switch {
		case r.Kind == "rewrite" && r.Semantic == "must_retain":
			c.retain[r.Case] = true
		case r.Kind != "fault":
		case r.Mode == mechanicalControl:
			c.control[r.Case] = true
			if r.ExecutionStatus != Transformed || !r.Clean() {
				c.controlFails[r.Case] = true
			}
		case r.Mode == mechanicalStale:
			c.stale[r.Case] = true
			if r.ExecutionStatus == Violation {
				c.staleNoticed[r.Case] = true
			}
		case r.ExecutionStatus == Violation:
			c.noticed[r.Case] = true
		default:
			c.missed[r.Case] = true
		}
	}
	var b strings.Builder
	b.WriteString("| Directory | programs that must retain | with a wrong reuse that was noticed | with a fault that was not noticed | safe programs with the same edit | of these, changed | safe programs given old contents | of these, noticed |\n|---|--:|--:|--:|--:|--:|--:|--:|\n")
	for _, k := range sortedKeys(by) {
		c := by[k]
		n := 0
		for id := range c.retain {
			if c.noticed[id] {
				n++
			}
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %d |\n", k, len(c.retain), n, len(c.missed), len(c.control), len(c.controlFails), len(c.stale), len(c.staleNoticed))
	}
	return b.String()
}

// Evidence is the whole table file. The programs give "directory n of m".
func Evidence(revision string, programs []string, recs []Record, open []string) string {
	var own, all []Record
	for _, r := range recs {
		if r.Mode == "all-flags" {
			all = append(all, r)
		} else {
			own = append(own, r)
		}
	}
	state, bad := SlotsState(recs)
	var b strings.Builder
	fmt.Fprintf(&b, "# challenge172: %s\n\n%s\n\nPrograms checked: %s. %d records.\n\n", revision, state, strings.Join(programs, ", "), len(recs))
	b.WriteString("Programs are counted once, whatever the number of tools, modes and runs. The columns from transformed to disabled add up to generated. " +
		"Only transformed is evidence about a rewrite. Disabled and a decline are not. A rewrite of storage that must be kept is a violation, also where the output did not change.\n\n")
	b.WriteString("## Each strategy with its own flag\n\n" + StrategyTable(own))
	if len(all) > 0 {
		b.WriteString("\n## All strategies at once\n\nA positive control may be declined here, because passes that touch one file together decline it.\n\n" + StrategyTable(all))
	}
	b.WriteString("\n## Would the comparison notice a wrong reuse?\n\n" + FaultTable(recs))
	if t := BytesTable(recs); t != "" {
		b.WriteString("\n## Coverage by bytes\n\nWhat the stock programs allocate in one run, from a heap profile of every allocation. All of it is counted. Unmatched is allocated in the standard library or without a frame of the program. " +
			"The programs are small and written to test decisions, so the shares say nothing about real programs.\n\n" + t)
	}
	b.WriteString("\n## Results that are not a pass\n\n")
	for _, p := range programs {
		if name, rest, _ := strings.Cut(p, " "); strings.HasPrefix(rest, "0 of ") {
			bad = append(bad, "NOT CHECKED: no program of "+name+" is in this evidence")
		}
	}
	if open = slices.Concat(bad, open); len(open) == 0 {
		b.WriteString("None.\n")
	} else {
		fmt.Fprintf(&b, "%d:\n\n", len(open))
		for _, o := range open {
			b.WriteString("- " + strings.ReplaceAll(o, "\n", " ") + "\n")
		}
	}
	return b.String()
}

// TableFile is the file with the table that belongs to a record file.
func TableFile(path string) string { return strings.TrimSuffix(path, ".jsonl") + ".table.md" }

// WriteEvidence writes the records, their diffs and the table. A run without
// rewrite records leaves no file that could pass for evidence.
func WriteEvidence(path, revision string, programs []string, recs []Record, open []string) error {
	if !slices.ContainsFunc(recs, func(r Record) bool { return r.Kind == "rewrite" }) {
		return fmt.Errorf("no rewrite was checked, so %s is not written", path)
	}
	if err := WriteJSONL(path, recs); err != nil {
		return err
	}
	return os.WriteFile(TableFile(path), []byte(Evidence(revision, programs, recs, open)), 0o644)
}

// MergeEvidence joins the evidence files of runs over different directories
// into the ones that a single run would have written. The records stay as they
// are, byte for byte; only the table is made anew. sizes gives the number of
// programs in each directory.
func MergeEvidence(out string, parts []string, sizes map[string]int, open func([]Record) []string) error {
	order := map[string]int{"rewrite": 1, "batch": 1, "native": 2, "plan": 3, "fault": 4, "bytes": 5} // as TestMain writes them
	type entry struct {
		line []byte
		rec  Record
	}
	var all []entry
	diffs := map[string]string{}
	seen, checked := map[string]string{}, map[string]map[string]bool{}
	for _, part := range parts {
		data, err := os.ReadFile(part)
		if err != nil {
			return err
		}
		more := map[string]string{}
		text, err := os.ReadFile(DiffsFile(part))
		if err := errors.Join(err, json.Unmarshal(text, &more)); err != nil {
			return fmt.Errorf("%s: %v", DiffsFile(part), err)
		}
		for k, v := range more {
			diffs[k] = v
		}
		for _, line := range bytes.SplitAfter(data, []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			e := entry{line: line}
			if err := json.Unmarshal(line, &e.rec); err != nil {
				return fmt.Errorf("%s: %v", part, err)
			}
			r := e.rec
			key := strings.Join([]string{r.Kind, r.Corpus, r.Case, r.Tool, r.Mode, strings.Join(r.Flags, " "), r.SourcePosition}, "|")
			switch {
			case order[r.Kind] == 0:
				return fmt.Errorf("%s: a record of kind %q", part, r.Kind)
			case seen[key] != "" && seen[key] != part:
				return fmt.Errorf("%s and %s both hold %s", seen[key], part, key)
			case len(all) > 0 && (r.Revision != all[0].rec.Revision || r.Unsafe != all[0].rec.Unsafe):
				return fmt.Errorf("%s is about %s, unsafe slots %v; %s is about %s, %v", parts[0], all[0].rec.Revision, all[0].rec.Unsafe, part, r.Revision, r.Unsafe)
			case r.EmittedDiff != "" && diffs[r.EmittedDiff] == "":
				return fmt.Errorf("%s: %s names a diff that is not in %s", part, r.Case, DiffsFile(part))
			}
			seen[key] = part
			if r.Kind == "rewrite" {
				if checked[r.Corpus] == nil {
					checked[r.Corpus] = map[string]bool{}
				}
				checked[r.Corpus][r.Case] = true
			}
			all = append(all, e)
		}
	}
	slices.SortStableFunc(all, func(a, b entry) int { return order[a.rec.Kind] - order[b.rec.Kind] })
	var lines []byte
	var recs []Record
	for _, e := range all {
		lines, recs = append(lines, e.line...), append(recs, e.rec)
	}
	if len(checked) == 0 {
		return errors.New("no part holds a rewrite")
	}
	var programs []string
	for k := range checked { // also one that is no challenge directory any more
		sizes[k] += 0
	}
	for _, k := range sortedKeys(sizes) { // a directory without a part is named
		programs = append(programs, fmt.Sprintf("%s %d of %d", k, len(checked[k]), sizes[k]))
	}
	return errors.Join(os.WriteFile(out, lines, 0o644), writeDiffs(DiffsFile(out), diffs),
		os.WriteFile(TableFile(out), []byte(Evidence(recs[0].Revision, programs, recs, open(recs))), 0o644))
}

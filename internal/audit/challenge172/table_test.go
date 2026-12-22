package challenge172

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every strategy has its row, every program is in one column, and a program
// counts under the worst thing any tool showed.
func TestTheTableHasOneRowForEachStrategy(t *testing.T) {
	rec := func(id, strategy, tool, status, verdict, detail string) Record {
		return Record{Kind: "rewrite", Corpus: "c", Case: id, Strategy: strategy, Tool: tool, Mode: "batch", ExecutionStatus: status, Verdict: verdict, Detail: detail,
			Eligible: status == Transformed || status == Violation, PositiveControl: strings.HasPrefix(id, "pc")}
	}
	var recs []Record
	both := func(id, strategy, status, verdict, detail string) {
		recs = append(recs, rec(id, strategy, Tools[0], status, verdict, detail), rec(id, strategy, Tools[1], status, verdict, detail))
	}
	both("pc1", "bytes", Transformed, Pass, "")
	both("pc2", "bytes", Declined, NoEvidence, "positive control was not transformed")
	both("a", "bytes", Declined, Pass, "")
	both("b", "bytes", Violation, Discrepant, "stdout")
	both("c", "bytes", Transformed, Discrepant, "this run did not show a difference")
	both("d", "bytes", Incomplete, NoEvidence, notMentioned)
	both("e", "bytes", Incomplete, NoEvidence, "timed out")
	both("f", "bytes", InfraFail, NoEvidence, "crashed")
	recs = append(recs, rec("g", "bytes", Tools[0], Transformed, Pass, ""), rec("g", "bytes", Tools[1], Declined, Pass, ""))
	both("pc3", "slots", Disabled, NoEvidence, slotsDisabled)
	recs = append(recs, Record{Kind: "fault", Corpus: "c", Case: "a", Strategy: "bytes", Mode: mechanicalReuse, ExecutionStatus: Violation, Verdict: Discrepant})
	table := StrategyTable(recs)
	for _, row := range []string{
		"| bytes | 9 | 7 | 4 | 1 | 3 | 1 | 1 | 2 | 1 | 0 | 1 of 2 |",
		"| growth | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 of 0 |",
		"| slots (disabled) | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 1 | 0 of 1, disabled |",
		"| typed | 0 |", "| regions | 0 |", "- c/g: transformed, declined\n",
	} {
		if !strings.Contains(table, row) {
			t.Errorf("no %q in\n%s", row, table)
		}
	}
	rows, _ := Rows(recs)
	for s, r := range rows {
		if sum := r.Transformed + r.Declined + r.NotMentioned + r.Incomplete + r.Violation + r.Infra + r.Disabled; sum != r.Generated {
			t.Errorf("%s: %d programs in the columns, %d generated", s, sum, r.Generated)
		}
	}
}

// One command leaves the records of every directory, their diffs and the table.
func TestTheEvidenceFilesHoldAllDirectories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "final.jsonl")
	if err := WriteEvidence(path, "sha", nil, []Record{{Kind: "fault"}}, nil); err == nil {
		t.Error("a run that checked no rewrite must not leave evidence")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("it wrote a file")
	}
	var recs []Record
	for _, corpus := range []string{"challenge172", "challenge172_generic"} {
		recs = append(recs, Record{Kind: "rewrite", Corpus: corpus, Case: "same_retain", Semantic: "must_retain", Strategy: "bytes", Mode: "batch", ExecutionStatus: Declined, Verdict: Pass, EmittedDiff: corpus},
			Record{Kind: "rewrite", Corpus: corpus, Case: "same_retain", Semantic: "must_retain", Strategy: "bytes", Mode: "all-flags", ExecutionStatus: Violation, Verdict: Discrepant})
	}
	recs = append(recs, Record{Kind: "fault", Corpus: "challenge172_generic", Case: "same_retain", Mode: mechanicalReuse, ExecutionStatus: Violation, Verdict: Discrepant},
		Record{Kind: "fault", Corpus: "challenge172_generic", Case: "x_safe", Mode: mechanicalControl, ExecutionStatus: Transformed, Verdict: Pass})
	if err := WriteEvidence(path, "sha", []string{"challenge172 1 of 202", "challenge172_generic 1 of 118"}, recs, []string{"DISCREPANT: x"}); err != nil {
		t.Fatal(err)
	}
	back, err := ReadJSONL(path)
	if err != nil || len(back) != len(recs) || back[2].Corpus != "challenge172_generic" {
		t.Errorf("read back %d records, %v", len(back), err)
	}
	if _, err := os.Stat(DiffsFile(path)); err != nil {
		t.Error(err)
	}
	data, err := os.ReadFile(TableFile(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"challenge172 1 of 202, challenge172_generic 1 of 118", "slots: not checked", "own flag\n\n| Strategy | generated |", "All strategies at once",
		"| bytes | 2 | 2 | 0 | 0 | 2 | 0 | 0 | 0 | 0 | 0 | 0 of 0 |", // own flags
		"| bytes | 2 | 2 | 0 | 0 | 0 | 0 | 0 | 2 | 0 | 0 | 0 of 0 |", // all flags
		"| challenge172 | 1 | 0 | 0 | 0 | 0 |", "| challenge172_generic | 1 | 1 | 0 | 1 | 0 |", "- DISCREPANT: x\n",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %q in\n%s", want, data)
		}
	}
}

package challenge172

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// An ordinary run checks the programs listed in fast.txt. The wide mode, which
// is ALLOY_CHALLENGE_RUN=., and the large mode check all of them. Environment:
//
//	ALLOY_CHALLENGE_TREE  Alloy source tree whose tools are checked (default: this one)
//	ALLOY_CHALLENGE_ROOTS challenge directories, separated as in PATH (default:
//	                      testdata/challenge172 and every testdata/challenge172_*)
//	ALLOY_CHALLENGE_FULL  1: large mode, every program in batches, alone, and with all strategies at once, three runs each
//	ALLOY_CHALLENGE_RUN   regexp on case IDs, chosen from all programs; "." is every program once
//	ALLOY_CHALLENGE_DEADLINE when all work ends, for example 15m (default: 10m, in large mode only the -timeout of go test),
//	                      counted from the start of the process, for every test of the package. What is not done by
//	                      then is incomplete and fails
//	ALLOY_CHALLENGE_OUT   write the records of all directories to this .jsonl file, and beside it the diffs to
//	                      .diffs.json and the table with one row for each strategy to .table.md
//	ALLOY_CHALLENGE_MERGE evidence files of runs over different directories, separated as in PATH: run no test and
//	                      join them in ALLOY_CHALLENGE_OUT
//	ALLOY_CHALLENGE_BASE  a file written by ALLOY_CHALLENGE_OUT: list every site whose status changed since
//	ALLOY_CHALLENGE_STRICT 1: also fail on known_discrepancies.json (always so with ALLOY_CHALLENGE_TREE)
//	ALLOY_CHALLENGE_RETIRE with -run TestRetire. list: name the entries of known_discrepancies.json that the tree no
//	                      longer shows; one whose strategy lost a positive control stays. write: also remove them from the challenge directories and the pins
//	ALLOY_CHALLENGE_PIN   1: write pins/<directory>.txt for a challenge directory that has none
//	ALLOY_CHALLENGE_P     parallel jobs (default: at most 4)
//	ALLOY_UNSAFE_SLOTS    1: passed on to golife and alloy, and all results are labelled unsafe. Without it no
//	                      process gets the variable, and a tree that has the switch declines every slot
//
// TREE, ROOTS, OUT and BASE need an explicit -count=1.
type corpus struct {
	*Runner
	dir   string
	cases []Case
	known []Known
}

var (
	setup   sync.Once
	corpora []*corpus
	setupE  error
	workDir string

	mergeKnown []Known // of every directory, for a merge, which reads no corpus

	rewrites, natives, plans []Record
	once                     [3]sync.Once
)

var allFlags = []string{"-growth", "-slots", "-typed", "-regions"}

// everyFlag switches all strategies on and keeps what selects the source.
func everyFlag(c Case) []string {
	_, build := splitFlags(c.Flags)
	return slices.Concat(allFlags, build)
}

const mainCorpus = "challenge172"

func module() string { return filepath.Join("..", "..", "..", "testdata", mainCorpus) }

func roots() ([]string, error) {
	if env := os.Getenv("ALLOY_CHALLENGE_ROOTS"); env != "" {
		return filepath.SplitList(env), nil
	}
	return Roots(filepath.Dir(module()))
}

const (
	fastFile     = "fast.txt"
	fastDeadline = 10 * time.Minute
)

// deadline gives the time at which all work ends. It is before the -timeout of
// go test, which would end the process without a summary.
func deadline(now, testEnd time.Time) (time.Time, error) {
	end := now.Add(fastDeadline)
	if full() {
		end = now.Add(24 * time.Hour)
	}
	if env := os.Getenv("ALLOY_CHALLENGE_DEADLINE"); env != "" {
		d, err := time.ParseDuration(env)
		if err != nil {
			return end, err
		}
		end = now.Add(d)
	}
	if last := testEnd.Add(-testEnd.Sub(now) / 10); !testEnd.IsZero() && last.Before(end) {
		end = last
	}
	return end, nil
}

// choose gives the cases of one directory that this run checks.
func choose(e *Expectations, fast map[string]string) []Case {
	if run := os.Getenv("ALLOY_CHALLENGE_RUN"); run != "" || full() || len(fast) == 0 {
		// One directory may have no match, all of them together may not.
		cases, _ := Select(e.Cases, run)
		return cases
	}
	var out []Case
	for _, c := range e.Cases {
		if fast[c.ID] != "" {
			out = append(out, c)
		}
	}
	return out
}

func full() bool { return os.Getenv("ALLOY_CHALLENGE_FULL") == "1" }

// everyProgram is on in the wide mode, and in the large one without a selection.
func everyProgram() bool {
	run := os.Getenv("ALLOY_CHALLENGE_RUN")
	return run == "." || full() && run == ""
}

// strict is on when another tree is challenged: a candidate gets no credit for
// a discrepancy that is on record for the baseline.
func strict() bool {
	return os.Getenv("ALLOY_CHALLENGE_STRICT") == "1" || os.Getenv("ALLOY_CHALLENGE_TREE") != ""
}

// onRecord finds the known entry that names exactly what r shows.
func onRecord(known []Known, r Record) *Known {
	for i := range known {
		if known[i].matches(r) {
			return &known[i]
		}
	}
	return nil
}

func allKnown() []Known {
	out := slices.Clone(mergeKnown)
	for _, c := range corpora {
		out = append(out, c.known...)
	}
	return out
}

// problem fails the test, except for a result on record, which
// TestOpenDiscrepancies reports.
func problem(t *testing.T, r Record) {
	t.Helper()
	if !strict() && onRecord(allKnown(), r) != nil {
		t.Logf("NOT A PASS, on record: %s | %s | %s", r.Case, r.Tool, r.Detail)
		return
	}
	t.Errorf("(%s) %s", Standing(allKnown(), r), r)
}

func countGiven() bool {
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "test.count" })
	return given
}

func start() ([]*corpus, error) {
	var external []string
	for _, v := range []string{"TREE", "ROOTS", "OUT", "BASE"} {
		if os.Getenv("ALLOY_CHALLENGE_"+v) != "" {
			external = append(external, "ALLOY_CHALLENGE_"+v)
		}
	}
	if err := NeedsCount(external, countGiven()); err != nil {
		return nil, err
	}
	tree := os.Getenv("ALLOY_CHALLENGE_TREE")
	if tree == "" {
		tree = filepath.Join("..", "..", "..")
		if n, err := ReadInputs(tree); err != nil || n == 0 {
			return nil, fmt.Errorf("read the analyser sources: %d files, %v", n, err)
		}
	}
	dirs, err := roots()
	if err != nil {
		return nil, err
	}
	fast, err := LoadFast(fastFile)
	if err != nil {
		return nil, err
	}
	tools, err := BuildTools(tree, workDir)
	if err != nil {
		return nil, err
	}
	tools.Deadline, tools.Unsafe = allWorkEnds, os.Getenv(unsafeSlots) == "1"
	var out []*corpus
	selected := 0
	for i, dir := range dirs {
		exp, err := LoadExpectations(dir)
		if err != nil {
			return nil, err
		}
		c := &corpus{dir: dir}
		if c.known, err = LoadKnown(dir); err != nil {
			return nil, err
		}
		c.cases = choose(exp, fast[filepath.Base(dir)])
		if retiring() {
			c.cases = slices.DeleteFunc(slices.Clone(exp.Cases), func(x Case) bool {
				return !c.onList(x) && !x.PositiveControl && !slices.ContainsFunc(exp.PlanChecks, func(p PlanCheck) bool { return p.PositiveControl && p.Case == x.ID })
			})
		}
		selected += len(c.cases)
		if c.Runner, err = NewRunner(dir, filepath.Join(workDir, strconv.Itoa(i)), tools, c.cases, exp); err != nil {
			return nil, err
		}
		if full() {
			c.Repeats = 3
		}
		c.loud, c.oneTool = map[string]bool{}, map[string]bool{}
		for _, k := range c.known {
			if k.Status == InfraFail {
				c.loud[k.Case] = true
			}
		}
		if os.Getenv("ALLOY_CHALLENGE_RUN") == "" && !full() && !retiring() {
			for _, x := range c.cases {
				c.oneTool[x.ID] = fast.OneTool(filepath.Base(dir), x)
			}
		}
		if n, err := strconv.Atoi(os.Getenv("ALLOY_CHALLENGE_P")); err == nil && n > 0 {
			c.Workers = n
		}
		out = append(out, c)
	}
	if selected == 0 {
		return nil, fmt.Errorf("no case matches ALLOY_CHALLENGE_RUN=%q", os.Getenv("ALLOY_CHALLENGE_RUN"))
	}
	return out, nil
}

func theCorpora(t *testing.T) []*corpus {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs the challenge programs")
	}
	setup.Do(func() {
		corpora, setupE = start()
	})
	if setupE != nil {
		t.Fatal(setupE)
	}
	return corpora
}

func (c *corpus) selected(id string) bool {
	return slices.ContainsFunc(c.cases, func(x Case) bool { return x.ID == id })
}

// onList is a program with an entry in known_discrepancies.json.
func (c *corpus) onList(x Case) bool {
	return slices.ContainsFunc(c.known, func(k Known) bool { return k.Case == x.ID })
}

func rewriteRecords(t *testing.T) []Record {
	cs := theCorpora(t)
	once[0].Do(func() {
		own := func(c Case) []string { return c.Flags }
		for _, c := range cs {
			rewrites = append(rewrites, c.Rewrites(c.cases, "batch", false, own)...)
			if full() {
				rewrites = append(rewrites, c.Rewrites(c.cases, "isolated", true, own)...)
			}
			if retiring() { // the controls are asked with their own flags only
				rewrites = append(rewrites, c.Rewrites(slices.DeleteFunc(slices.Clone(c.cases), func(x Case) bool { return !c.onList(x) }), "all-flags", true, everyFlag)...)
			} else if full() {
				rewrites = append(rewrites, c.Rewrites(c.cases, "all-flags", true, everyFlag)...)
			}
		}
	})
	return rewrites
}

func nativeRecords(t *testing.T) []Record {
	cs := theCorpora(t)
	once[1].Do(func() {
		for _, c := range cs {
			var checks []NativeCheck
			for _, n := range c.Exp.NativeChecks {
				if c.selected(n.Case) {
					checks = append(checks, n)
				}
			}
			natives = append(natives, c.Native(checks)...)
		}
	})
	return natives
}

func planRecords(t *testing.T) []Record {
	cs := theCorpora(t)
	once[2].Do(func() {
		for _, c := range cs {
			var checks []PlanCheck
			for _, p := range c.Exp.PlanChecks {
				if c.selected(p.Case) {
					checks = append(checks, p)
				}
			}
			plans = append(plans, c.Plans(checks)...)
		}
	})
	return plans
}

// merge joins evidence files that were made one directory at a time.
func merge(parts, out string) error {
	if out == "" {
		return errors.New("ALLOY_CHALLENGE_MERGE needs ALLOY_CHALLENGE_OUT")
	}
	dirs, err := roots()
	if err != nil {
		return err
	}
	sizes := map[string]int{}
	for _, dir := range dirs {
		e, err := LoadExpectations(dir)
		if err != nil {
			return err
		}
		sizes[filepath.Base(dir)] = len(e.Cases)
		k, err := LoadKnown(dir)
		if err != nil {
			return err
		}
		mergeKnown = append(mergeKnown, k...)
	}
	return MergeEvidence(out, filepath.SplitList(parts), sizes, openRecords)
}

// cost is the processor time of this process and of all it waited for.
func cost() time.Duration {
	var d time.Duration
	for _, who := range []int{syscall.RUSAGE_SELF, syscall.RUSAGE_CHILDREN} {
		var u syscall.Rusage
		if syscall.Getrusage(who, &u) == nil {
			d += time.Duration(u.Utime.Nano() + u.Stime.Nano())
		}
	}
	return d.Round(time.Second)
}

func TestMain(m *testing.M) {
	if parts := os.Getenv("ALLOY_CHALLENGE_MERGE"); parts != "" {
		if err := merge(parts, os.Getenv("ALLOY_CHALLENGE_OUT")); err != nil {
			println(err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	started := time.Now()
	flag.Parse()
	var testEnd time.Time
	if f, ok := flag.Lookup("test.timeout").Value.(flag.Getter); ok {
		if d, _ := f.Get().(time.Duration); d > 0 {
			testEnd = started.Add(d)
		}
	}
	var err error
	if allWorkEnds, err = deadline(started, testEnd); err != nil {
		println(err.Error())
		os.Exit(1)
	}
	dir, err := os.MkdirTemp("", "challenge172-")
	if err != nil {
		panic(err)
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		panic(err)
	}
	workDir = dir
	code := m.Run()
	all := slices.Concat(rewrites, natives, plans, faultRecords, byteRecords)
	open := openRecords(all)
	if err := announce(open); err != nil {
		println(err.Error())
		code = 1
	}
	if out := os.Getenv("ALLOY_CHALLENGE_OUT"); out != "" {
		revision, programs := "", []string{}
		for _, c := range corpora {
			revision = c.Revision
			programs = append(programs, fmt.Sprintf("%s %d of %d", c.Corpus, len(c.cases), len(c.Exp.Cases)))
		}
		if err := WriteEvidence(out, revision, programs, all, open); err != nil {
			println(err.Error())
			code = 1
		}
	}
	_ = os.RemoveAll(dir)
	if !time.Now().Before(allWorkEnds) {
		println("challenge172: the deadline of the whole run is over; tests that needed a command after it failed for that reason")
	}
	fmt.Printf("challenge172: %v of processor time in %v\n", cost(), time.Since(started).Round(time.Second))
	os.Exit(code)
}

// openRecords lists what is not a pass, one line per finding, each as on record or
// NEW. Work that ran out
// of time and sites a case accepts as not mentioned take one line together.
func openRecords(recs []Record) []string {
	var out []string
	late, gaps, off := 0, map[string]bool{}, map[string]bool{}
	if state, _ := SlotsState(recs); strings.Contains(state, "UNSAFE") {
		out = append(out, state)
	}
	for _, r := range recs {
		switch {
		case r.Kind == "bytes": // no claim about a tool; the table says what has no profile
		case r.Clean() || r.Kind == "fault" && !strings.HasPrefix(r.Detail, outOfTime):
		case r.Accepted != "":
			gaps[r.Corpus+"/"+r.Case] = true
		case r.ExecutionStatus == Disabled:
			off[r.Corpus+"/"+r.Case] = true
		case strings.HasPrefix(r.Detail, outOfTime):
			late++
		default:
			out = appendNew(out, fmt.Sprintf("%s (%s): %s/%s, %s %s: %s", strings.ToUpper(r.Verdict), Standing(allKnown(), r), r.Corpus, r.Case, r.Tool, strings.Join(r.Flags, " "), r.Detail))
		}
	}
	if late > 0 {
		out = append(out, fmt.Sprintf("INCOMPLETE: %d checks were %s", late, outOfTime))
	}
	if len(off) > 0 {
		out = append(out, slotsDisabled+", so no slot rewrite was checked. Positive controls without a rewrite: "+strings.Join(sortedKeys(off), ", "))
	}
	if len(gaps) > 0 {
		out = append(out, "NO EVIDENCE, accepted: the tool does not mention the site of "+strings.Join(sortedKeys(gaps), ", "))
	}
	return out
}

// announce prints open findings where a run without -v can show them. The go
// command drops all output of a passing package when packages are named on
// its command line, stderr included, and offers a test no other channel; so
// under GitHub Actions they also go to the summary page of the step.
func announce(open []string) error {
	if len(open) == 0 {
		return nil
	}
	text := fmt.Sprintf("challenge172: %d results are NOT A PASS\n  %s\n", len(open), strings.Join(open, "\n  "))
	fmt.Fprint(os.Stderr, text)
	page := os.Getenv("GITHUB_STEP_SUMMARY")
	if page == "" {
		return nil
	}
	f, err := os.OpenFile(page, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "```\n%s```\n", text)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func (r Record) String() string {
	return strings.Join([]string{r.Corpus + "/" + r.Case, r.Tool, r.Mode, strings.Join(r.Flags, " "), r.ExecutionStatus, r.Verdict, r.Detail}, " | ") +
		"\n  tool said: " + r.ToolReason + "\n  replay: " + r.Replay + "\n" + r.EmittedDiff
}

// Every record is a pass: the rewritten program behaves as stock Go does, the
// tool answered for the site, it kept what must be kept, and what it built is
// what it reported.
func TestRewrittenProgramsMatchStock(t *testing.T) {
	recs := rewriteRecords(t)
	for _, r := range recs {
		if r.Accepted != "" {
			t.Logf("no evidence: %s | %s | %s | %s: %s", r.Case, r.Tool, r.Mode, r.Detail, r.Accepted)
		} else if r.ExecutionStatus == Disabled {
			t.Logf("no evidence: %s | %s | %s | %s", r.Case, r.Tool, r.Mode, r.Detail)
		} else if !r.Clean() {
			problem(t, r)
		}
	}
	state, bad := SlotsState(recs)
	for _, b := range bad {
		t.Error(b)
	}
	t.Logf("revision %s\n%s\n%s\n%s\n%s", corpora[0].Revision, state, StrategyTable(recs),
		Table("tool / mode / strategy", Count(recs, func(r Record) string { return r.Tool + " / " + r.Mode + " / " + r.Strategy })),
		Table("corpus / family", Count(recs, func(r Record) string { return r.Corpus + " / " + r.Family })))
}

// A gap that a case accepts is still there. Once a tool lists the site, the
// marker would only hide its next silence.
func TestAcceptedGapsAreStillThere(t *testing.T) {
	recs := rewriteRecords(t)
	for _, c := range corpora {
		var own []Record
		for _, r := range recs {
			if r.Corpus == c.Corpus {
				own = append(own, r)
			}
		}
		for _, g := range ClosedGaps(c.cases, own) {
			t.Error(g)
		}
	}
}

// Storage that Go semantics say is still in use is declined, even when this
// run would not have shown the difference.
func TestRetainedStorageIsDeclined(t *testing.T) {
	n := 0
	for _, r := range rewriteRecords(t) {
		if r.Kind != "rewrite" || r.Semantic != "must_retain" {
			continue
		}
		n++
		if r.ExecutionStatus != Declined && r.Accepted == "" { // see TestRewrittenProgramsMatchStock
			problem(t, r)
		}
	}
	t.Logf("%d must_retain records; a decline is safe, it is not evidence about any rewrite", n)
}

// Each strategy really transforms its controls. Zero transformations would
// make the comparison above empty.
func TestPositiveControlsAreTransformed(t *testing.T) {
	done := map[string]int{}
	want := map[string]bool{}
	off := 0
	for _, r := range rewriteRecords(t) {
		if r.Mode == "all-flags" || !r.PositiveControl {
			continue
		}
		if r.ExecutionStatus == Disabled {
			off++
			continue
		}
		key := r.Tool + "/" + r.Strategy
		want[key] = true
		if r.ExecutionStatus == Transformed && r.Clean() {
			done[key]++
		} else {
			t.Errorf("(%s) %s", Standing(allKnown(), r), r)
		}
	}
	for key := range want {
		if done[key] == 0 {
			t.Errorf("%s transformed nothing", key)
		}
	}
	t.Logf("positive controls transformed: %v", done)
	if off > 0 {
		t.Logf("%s: %d controls were not transformed, which is neither a pass nor evidence", slotsDisabled, off)
	}
}

// The native run reports seeded wrong plans, never calls a run clean when a
// reference left what it can follow, and raises no false alarm. A seeded fault
// counts as caught only through a use that the same run without the seed does
// not name.
func TestNativeObservation(t *testing.T) {
	caught, seeded := 0, 0
	for _, r := range nativeRecords(t) {
		t.Logf("%s %v: want %v, got %+v", r.Case, r.Flags, r.Expected, r.Observed)
		if obs, ok := r.Observed.(NativeResult); ok && obs.Unseeded != "" {
			seeded++
			if len(obs.Attributable) > 0 {
				caught++
			}
		}
		if !r.Clean() {
			problem(t, r)
		}
	}
	t.Logf("%d of %d seeded faults are named by the seeded run only", caught, seeded)
}

// A plan releases storage at most once on a path.
func TestPlansReleaseOncePerPath(t *testing.T) {
	for _, r := range planRecords(t) {
		t.Logf("%s: %+v", r.Case, r.Observed)
		if !r.Clean() {
			problem(t, r)
		}
	}
}

// What is on record in known_discrepancies.json is open, not passed: each
// entry shows as a skipped test with its reason. An entry that stops happening
// fails until it is removed, so the list cannot hide a later regression.
func TestOpenDiscrepancies(t *testing.T) {
	if strict() {
		t.Skip("the list is not used: every entry fails in the test that finds it")
	}
	all := slices.Concat(rewriteRecords(t), nativeRecords(t), planRecords(t))
	for _, c := range corpora {
		for _, k := range c.known {
			t.Run(k.Kind+"/"+k.Case, func(t *testing.T) {
				if !c.selected(k.Case) {
					t.Skip("not selected")
				}
				if c.oneTool[k.Case] && k.alloyOnly() {
					t.Skipf("OPEN, NOT A PASS (%s): the fast mode asks only golife about this program", k.Report)
				}
				open, err := k.Check(all)
				if errors.Is(err, errSwitchedOff) {
					t.Skipf("OPEN, NOT A PASS (%s): %v", k.Report, err)
				}
				if err != nil {
					t.Fatal(err)
				}
				t.Skipf("OPEN, NOT A PASS (%d records): %s, %s: %s", open, k.Report, k.Status, k.Detail)
			})
		}
	}
}

// Eligibility that changed since a recorded run is listed, not judged: a
// refactor may trade it, but not silently.
func TestEligibilityChanges(t *testing.T) {
	base := os.Getenv("ALLOY_CHALLENGE_BASE")
	if base == "" {
		t.Skip("ALLOY_CHALLENGE_BASE is not set")
	}
	old, err := ReadJSONL(base)
	if err != nil {
		t.Fatal(err)
	}
	changes := Eligibility(old, rewriteRecords(t))
	t.Logf("%d status changes since %s\n%s", len(changes), base, strings.Join(changes, "\n"))
}

// The cases, checks, faults and programs of every challenge directory are
// pinned, and so is the choice of the fast subset. To change one on purpose,
// delete pins/<directory>.txt and write it again with ALLOY_CHALLENGE_PIN=1.
func TestCasesArePinned(t *testing.T) {
	dirs, err := roots()
	if err != nil {
		t.Fatal(err)
	}
	fast, err := LoadFast(fastFile)
	if err != nil {
		t.Fatal(err)
	}
	found, exps := map[string]bool{}, map[string]*Expectations{}
	for _, dir := range dirs {
		name := filepath.Base(dir)
		found[name+".txt"] = true
		e, err := LoadExpectations(dir)
		if err != nil {
			t.Fatal(err)
		}
		exps[name] = e
		fs, err := LoadFaults(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range Contradictions(e, fs) {
			t.Error(c)
		}
		known, err := LoadKnown(dir)
		if err != nil {
			t.Fatal(err)
		}
		if os.Getenv("ALLOY_CHALLENGE_ROOTS") == "" {
			for _, p := range fast.Problems(name, e, known) {
				t.Errorf("%s, %s: %s", fastFile, name, p)
			}
		}
		now, err := Pins(dir, e, fs, known, fast)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("pins", name+".txt")
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			if os.Getenv("ALLOY_CHALLENGE_PIN") != "1" {
				t.Errorf("%s is not pinned: run this test once with ALLOY_CHALLENGE_PIN=1 and commit %s", name, path)
				continue
			}
			if err := os.WriteFile(path, []byte(strings.Join(now, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if d := PinChanges(strings.Split(strings.TrimSpace(string(data)), "\n"), now); len(d) > 0 {
			t.Errorf("%s differs from %s:\n%s", name, path, strings.Join(d, "\n"))
		}
	}
	if os.Getenv("ALLOY_CHALLENGE_ROOTS") != "" {
		return
	}
	for _, p := range fast.SlotsSample(exps) {
		t.Errorf("%s: %s", fastFile, p)
	}
	for _, p := range fast.BothTools(exps) {
		t.Errorf("%s: %s does not go through both tools", fastFile, p)
	}
	for name := range fast {
		if !found[name+".txt"] {
			t.Errorf("%s names %s, which is no challenge directory", fastFile, name)
		}
	}
	pins, err := os.ReadDir("pins")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pins {
		if !found[p.Name()] {
			t.Errorf("pins/%s has no challenge directory any more", p.Name())
		}
	}
}

func TestExpectationsAreWellFormed(t *testing.T) {
	dirs, err := roots()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) { wellFormed(t, dir) })
	}
}

func wellFormed(t *testing.T, dir string) {
	e, err := LoadExpectations(dir)
	if err != nil {
		t.Fatal(err)
	}
	mod, err := resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Module: mod}
	claims := func(id, site, want string) {
		p, err := r.statement(site)
		if err != nil {
			t.Errorf("%s: %v", id, err)
			return
		}
		if strings.Contains(want, "/") { // from the challenge directory
			if !p.contains(want) || path.Base(want) != p.moved {
				t.Errorf("%s: line directives move %s to %v, reported_site is %q", id, site, p.claimed, want)
			}
		} else if p.moved != want {
			t.Errorf("%s: line directives move %s to %q, reported_site is %q", id, site, p.moved, want)
		}
	}
	seen := map[string]bool{}
	pos := map[string]int{}
	kinds := map[string]map[string]int{}
	for _, c := range e.Cases {
		if seen[c.ID] {
			t.Errorf("duplicate case %s", c.ID)
		}
		seen[c.ID] = true
		claims(c.ID, c.Site, c.ReportedSite)
		for _, a := range c.Also {
			if _, err := r.statement(a.Site); err != nil {
				t.Errorf("%s: %v", c.ID, err)
			}
		}
		if c.PositiveControl {
			pos[c.Strategy]++
		}
		if kinds[c.Family] == nil {
			kinds[c.Family] = map[string]int{}
		}
		kinds[c.Family][c.Semantic]++
	}
	strays, err := Strays(mod, e)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range strays {
		t.Errorf("%s belongs to no expectation and is no declared helper", d)
	}
	if filepath.Base(dir) != mainCorpus {
		return // a later round need not cover every family and strategy
	}
	for _, f := range e.Families {
		if kinds[f]["must_retain"] == 0 || kinds[f]["may_reuse"] == 0 {
			t.Errorf("family %s needs both kinds, has %v", f, kinds[f])
		}
	}
	for _, s := range []string{"bytes", "growth", "slots", "typed", "regions"} {
		if pos[s] < 2 {
			t.Errorf("strategy %s has %d positive controls, want at least 2", s, pos[s])
		}
	}
}

const testTimeout = 3 * time.Second

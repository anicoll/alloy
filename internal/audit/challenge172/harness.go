// Package challenge172 compares Alloy's ownership decisions with what the
// programs in testdata/challenge172, and in every testdata/challenge172_*, really
// do (#172). The expected behaviour
// is read from expectations.json, which was written from Go semantics and
// stock runs; no analyser result is ever used as an expectation.
package challenge172

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

// Execution statuses of the #171/#172 handoff contract.
const (
	Declined    = "declined"    // the tool named the site and refused it
	Unchanged   = "unchanged"   // nothing was seeded or rewritten (native and plan records only)
	Transformed = "transformed" // the emitted source differs, was built, run and matched stock
	Incomplete  = "incomplete"  // no answer: a timeout, or a site the tool never mentions
	Violation   = "violation"   // the rewritten program behaved differently from stock Go
	InfraFail   = "infrastructure_failure"
	Disabled    = "disabled" // a slots positive control on a tree that switches slots off
)

// Verdicts. Only Pass is clean.
const (
	Pass       = "pass"
	Discrepant = "discrepant"
	NoEvidence = "no_evidence"
)

// Behaviour is everything one run of a program shows from outside.
type Behaviour struct {
	Stdout   string `json:"stdout"`
	ExitCode int    `json:"exit_code"`
	Panic    string `json:"panic"`
	TimedOut bool   `json:"timed_out,omitempty"`
	// Stderr is what stands before the goroutine traces. It is compared
	// between the two runs, expectations.json does not record it.
	Stderr string `json:"-"`
}

type SiteExpectation struct {
	Site     string `json:"site"`
	Semantic string `json:"semantic"`
}

type Case struct {
	ID              string            `json:"id"`
	Family          string            `json:"family"`
	Strategy        string            `json:"strategy"`
	Flags           []string          `json:"flags"`
	Patterns        []string          `json:"patterns"`
	Site            string            `json:"site"`
	Semantic        string            `json:"semantic"`
	PositiveControl bool              `json:"positive_control"`
	Acceptable      []string          `json:"acceptable"`
	Also            []SiteExpectation `json:"also"`
	Expected        Behaviour         `json:"expected"`
	Why             string            `json:"why"`
	Tags            []string          `json:"tags"`
	// Module and Test belong together: the directory of a module of its own
	// and the go test command that shows what the program alone does not.
	Module string    `json:"module"`
	Test   *TestSpec `json:"test"`
	// Run is the main package that shows the rewrite, where the patterns, the
	// packages the tool is asked about, do not name it. It is resolved in
	// RunModule, or else in Module. With Module it may also be the pattern, and
	// Test may come with it: then the program and the test must both match stock.
	Run       string `json:"run"`
	RunModule string `json:"run_module"`
	// BuildTags is added to Flags as -tags when the expectations are read.
	BuildTags string `json:"build_tags"`
	// ReportedSite is where line directives move Site, relative to its file or,
	// with a slash in it, to the challenge directory.
	ReportedSite string `json:"reported_site"`
	// IfReused and IfNotZeroed are the output of a hand-made wrong rewrite, as
	// a string (stdout) or as a Behaviour.
	IfReused    json.RawMessage `json:"if_reused"`
	IfNotZeroed json.RawMessage `json:"if_not_zeroed"`
	// IfNotCleared is another name of IfNotZeroed. BadRewrite says what the
	// wrong rewrite did: with it, IfReused can also be about reuse that is
	// allowed and changes something else than the contents.
	IfNotCleared json.RawMessage `json:"if_not_cleared"`
	BadRewrite   string          `json:"bad_rewrite"`
	Added        string          `json:"added"` // for the reader only
	// AcceptUnmentioned says why a report without this site is tolerated, as
	// long as the program is the stock program. It is no evidence.
	AcceptUnmentioned string `json:"accept_unmentioned"`
}

// TestSpec is a go test command that must pass with stock Go.
type TestSpec struct {
	Command  []string `json:"command"` // go test ARGS
	ExitCode int      `json:"exit_code"`
	IfReused string   `json:"if_reused"` // what the test prints when it fails
	// Which of the fields below is set follows from test_is, see TestSpec.means.
	//
	// Name is the name of the test. The lines the test prints with testMark are
	// the output of the case.
	Name string `json:"name,omitempty"`
	// Package is the package of the case. The results and the errors of its tests
	// are the output of the case.
	Package string `json:"package,omitempty"`
	// Beside is set for the test of a case with run. The name is then the
	// pattern of go test -run over the patterns of the case, the output of the
	// case is that of the program, and the test must pass.
	Beside bool `json:"beside,omitempty"`
	// Pattern names packages of the module of the case. The stock test must run
	// a test and pass; the output of the case is empty.
	Pattern string `json:"pattern,omitempty"`

	text string // in expectations.json, when it is no object
}

// The meanings of a test that is one string. Each challenge directory with a
// test names one of them as test_is, because the string alone does not tell: "."
// is a package pattern and as good a regular expression.
const (
	testIsCommand        = "command"         // no string but a TestSpec
	testIsName           = "name"            // one test, in the module of the case, without a run
	testIsPackage        = "package"         // the package of the case
	testIsRunPattern     = "run_pattern"     // go test -run over the patterns of a case with a run
	testIsPackagePattern = "package_pattern" // go test, in the module of the case
)

const testMark = "gx: "

// UnmarshalJSON reads the command as an object or as the string that test_is
// explains.
func (t *TestSpec) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		err := json.Unmarshal(data, &t.text)
		if err == nil && t.text == "" {
			err = errors.New("the test is empty")
		}
		return err
	}
	type plain TestSpec // without this method
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*plain)(t))
}

// means gives the test of a case the one meaning that its directory names, and
// fails when the test cannot have it.
func (t *TestSpec) means(meaning, module string, c Case) error {
	if (t.text == "") != (meaning == testIsCommand) {
		return fmt.Errorf("test_is %q does not fit the form of the test %q", meaning, t.text)
	}
	names := func() error {
		for _, name := range strings.Split(t.text, "|") {
			if !token.IsIdentifier(name) || !strings.HasPrefix(name, "Test") {
				return fmt.Errorf("%q is not the name of a test", t.text)
			}
		}
		return nil
	}
	if t.text != "" {
		t.Command = []string{"go", "test", "-count=1", "-v"}
	}
	switch meaning {
	case testIsCommand:
	case testIsName:
		if c.Run != "" {
			return errors.New("the name of a test excludes a run")
		}
		t.Name = t.text
		t.Command = append(t.Command, "-run=^"+t.Name+"$", ".")
		return names()
	case testIsRunPattern:
		if c.Run == "" {
			return errors.New("a pattern for go test -run needs a run")
		}
		t.Name, t.Beside = t.text, true
		t.Command = slices.Concat(t.Command, []string{"-run=" + t.Name}, c.Patterns)
		return names()
	case testIsPackage:
		t.Package = t.text
		t.Command = append(t.Command, t.Package)
	case testIsPackagePattern:
		if t.text != "." && !strings.HasPrefix(t.text, "./") {
			return fmt.Errorf("%q is not a package pattern of the module", t.text)
		}
		if c.Module == "" || c.Run != "" || c.Expected != (Behaviour{}) {
			return errors.New("a package pattern needs a module, no run, and an empty expected output")
		}
		dir := strings.TrimSuffix(strings.TrimSuffix(t.text, "..."), "/")
		if st, err := os.Stat(filepath.Join(module, c.Module, dir)); err != nil || !st.IsDir() || !filepath.IsLocal(dir) {
			return fmt.Errorf("the package pattern %q names no directory of module %s", t.text, c.Module)
		}
		t.Pattern = t.text
		t.Command = append(t.Command, t.Pattern)
	default:
		return fmt.Errorf("test_is %q is no meaning of a test", meaning)
	}
	return nil
}

// NativeCheck is an expectation about `golife run -shadow=native`.
type NativeCheck struct {
	Case, Plan, Mutate, Want, Why string
}

// PlanCheck is an expectation about the release points `golife analyse` prints.
type PlanCheck struct {
	Case               string  `json:"case"`
	Function           string  `json:"function"`
	Site               string  `json:"site"`
	Paths              [][]int `json:"paths"`
	MaxReleasesPerPath int     `json:"max_releases_per_path"`
	// Acceptable holds Unchanged, for a plan with releases that keeps the limit,
	// and Declined where a report that names why it plans none is right too.
	Acceptable []string `json:"acceptable"`
	// PositiveControl is a site whose plan must have exactly the limit on every
	// path, so that a tool that declines everything does not look right.
	PositiveControl bool   `json:"positive_control"`
	Why             string `json:"why"`
	KnownOpen       string `json:"known_open"` // for the reader: excuses nothing, see Known
}

type Expectations struct {
	Schema int `json:"schema"`
	// Helpers names the directories that belong to no case, with the reason.
	Helpers      map[string]string `json:"helpers"`
	Families     []string          `json:"families"`
	TestIs       string            `json:"test_is"` // what test means in this directory
	Cases        []Case            `json:"cases"`
	NativeChecks []NativeCheck     `json:"native_checks"`
	PlanChecks   []PlanCheck       `json:"plan_checks"`

	// For the reader only.
	About       string          `json:"about"`
	Baseline    string          `json:"baseline"`
	Environment json.RawMessage `json:"environment"`
	Commands    []string        `json:"commands"`
	Meaning     json.RawMessage `json:"meaning"`
	Counts      json.RawMessage `json:"counts"`
	Corrections []string        `json:"corrections"`
}

// AllocationID is the static identity of the handoff contract, without the
// fields only the analyser can fill in. It never holds an instance or a
// generation.
type AllocationID struct {
	Package string `json:"package"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// Record is one line of evidence: one case and one tool.
type Record struct {
	Schema          int          `json:"schema"`
	Corpus          string       `json:"corpus"`
	Kind            string       `json:"kind"` // rewrite, batch, native, plan, fault or bytes
	Revision        string       `json:"revision"`
	Case            string       `json:"case"`
	Family          string       `json:"family"`
	Tool            string       `json:"tool"`
	Mode            string       `json:"mode"`
	Flags           []string     `json:"flags"`
	Allocation      AllocationID `json:"allocation_id"`
	Strategy        string       `json:"strategy"`
	SourcePosition  string       `json:"source_position"`
	Semantic        string       `json:"semantic,omitempty"`
	PositiveControl bool         `json:"positive_control,omitempty"`
	// Reported is false when the tool never mentioned the site.
	Reported bool `json:"reported"`
	// Eligible is true when the tool said it would rewrite the site.
	Eligible bool `json:"eligible"`
	// AppliedStrategy is the strategy the tool says it used at the site.
	AppliedStrategy string   `json:"applied_strategy,omitempty"`
	ToolReason      string   `json:"tool_reason,omitempty"`
	ToolPosition    string   `json:"tool_position,omitempty"`
	ToolSiteID      string   `json:"tool_site_id,omitempty"`
	OtherRewritten  []string `json:"other_rewritten,omitempty"`
	ExecutionStatus string   `json:"execution_status"`
	Expected        any      `json:"expected"`
	Observed        any      `json:"observed"`
	Verdict         string   `json:"verdict"`
	// AsRecorded is true when a fault shows exactly the if_reused of its case.
	AsRecorded bool   `json:"as_recorded,omitempty"`
	Detail     string `json:"detail,omitempty"`
	// Seeded is what the tool says about a fault in its analysis.
	Seeded *Seeded `json:"seeded_fault,omitempty"`
	// Accepted is why the case tolerates that its site is not mentioned. The
	// record stays incomplete, without evidence.
	Accepted string `json:"accepted_gap,omitempty"`
	// EmittedDiff is the diff itself in memory and, in a written file, a
	// "sha256:..." key into the .diffs.json file beside it.
	EmittedDiff string `json:"emitted_diff,omitempty"`
	Replay      string `json:"replay"`

	// Unsafe is true when the tools ran with ALLOY_UNSAFE_SLOTS=1.
	Unsafe bool `json:"unsafe_slots,omitempty"`

	slotsOff   bool // see strategyDisabled
	slotsUsed  bool // some slot of the program was rewritten
	toolFailed bool // the tool, or the build of its output, gave no result
}

// Clean reports whether the record is evidence for the tool. Nothing but a
// pass is.
func (r Record) Clean() bool { return r.Verdict == Pass }

// Runner runs the checks of one Alloy source tree.
type Runner struct {
	Corpus   string // name of the challenge directory
	Module   string // the challenge directory, symlinks resolved
	ModPath  string // its module path
	Tree     string // the Alloy source tree whose tools are checked
	Revision string
	Work     string // private scratch directory
	Exp      *Expectations
	Workers  int
	// ToolTimeout bounds one golife, alloy or go command; RunTimeout one run
	// of a challenge program.
	ToolTimeout, RunTimeout time.Duration
	// Repeats runs each program this often, with differing GOMAXPROCS.
	Repeats int
	// Deadline, when set, ends all work: what is not done by then is
	// incomplete.
	Deadline time.Time
	// loud holds the cases that are on record as ending their batch. They run
	// alone, which saves the search for them and changes no answer.
	loud map[string]bool
	// oneTool holds the cases that only the first tool is asked about, see Fast.
	oneTool map[string]bool
	// Unsafe passes ALLOY_UNSAFE_SLOTS=1 on to golife and alloy.
	Unsafe bool

	golife, alloy string
	stockDir      string
	stockErr      map[string]string
	spans         sync.Map
	stockCases    []Case
	refMu         sync.Mutex // guards the programs sameProgram builds
	stockTests    sync.Map   // by case, flags, GOMAXPROCS and the text of the case: both tools and the faults share one run
	nativeRuns    sync.Map   // by tool, case, plan and seed: a check and the controls of others share one run
}

// ToolSet holds the two front ends of one Alloy source tree.
type ToolSet struct {
	Tree, Revision string
	Deadline       time.Time // see Runner
	Unsafe         bool      // see Runner
	golife, alloy  string
}

// BuildTools builds golife and alloy of a source tree.
func BuildTools(tree, work string) (*ToolSet, error) {
	abs, err := filepath.Abs(tree)
	if err != nil {
		return nil, err
	}
	bin := filepath.Join(work, "tools")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return nil, err
	}
	if res := run(abs, toolTimeout, nil, "go", "build", "-o", bin+"/", "./cmd/golife", "./cmd/alloy"); res.err != nil {
		return nil, fmt.Errorf("build the tools of %s: %v\n%s", abs, res.err, res.stderr)
	}
	return &ToolSet{Tree: abs, Revision: revision(abs), golife: filepath.Join(bin, "golife"), alloy: filepath.Join(bin, "alloy")}, nil
}

const toolTimeout = 4 * time.Minute

// NewRunner builds the stock programs of one challenge directory under work.
func NewRunner(module, work string, tools *ToolSet, cases []Case, exp *Expectations) (*Runner, error) {
	r := &Runner{Corpus: filepath.Base(module), Tree: tools.Tree, Revision: tools.Revision, golife: tools.golife, alloy: tools.alloy, Deadline: tools.Deadline, Unsafe: tools.Unsafe,
		Work: work, Exp: exp, Repeats: 1, Workers: min(4, runtime.GOMAXPROCS(0)), ToolTimeout: toolTimeout, RunTimeout: 20 * time.Second,
		stockDir: filepath.Join(work, "stock"), stockErr: map[string]string{}}
	var err error
	if r.Module, err = resolve(module); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	res := r.run(r.Module, time.Minute, nil, "go", "list", "-m")
	if res.err != nil {
		return nil, fmt.Errorf("%s is not a module: %s", r.Module, res.explain())
	}
	r.ModPath = strings.TrimSpace(res.stdout)
	if _, err := readAll(r.Module); err != nil { // the programs are inputs too, see ReadInputs
		return nil, err
	}
	r.buildStock(cases)
	return r, nil
}

// resolve gives the one spelling of a directory that Go's overlay matches.
func resolve(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// buildStock builds the stock programs, with the build flags of their cases.
func (r *Runner) buildStock(cases []Case) {
	var programs []Case
	for _, c := range cases {
		if c.Test == nil || c.Run != "" {
			programs = append(programs, c)
		}
	}
	r.stockCases = append(r.stockCases, programs...)
	isolate(programs, func(cs []Case) string {
		res := r.build(cs, r.stockDir)
		if res.err == nil {
			return ""
		}
		if len(cs) == 1 {
			r.stockErr[cs[0].ID] = res.explain()
		}
		return res.stderr + res.stdout
	})
}

// splitFlags separates what golife and alloy analyse take from what only go
// build takes. Build tags are for both.
func splitFlags(flags []string) (tool, build []string) {
	for _, f := range flags {
		name, _, _ := strings.Cut(strings.TrimLeft(f, "-"), "=")
		switch name {
		case "trimpath", "mod", "buildvcs":
			build = append(build, f)
		case "tags":
			build = append(build, f)
			tool = append(tool, f)
		default:
			tool = append(tool, f)
		}
	}
	return tool, build
}

// isolate runs try on all cases at once, and on ever smaller parts of what
// fails. One bad case among n costs two more runs when the message names it,
// and about 2 log n otherwise.
func isolate(cases []Case, try func([]Case) string) {
	if len(cases) == 0 {
		return
	}
	if msg := try(cases); msg != "" && len(cases) > 1 {
		for _, part := range parts(cases, msg) {
			isolate(part, try)
		}
	}
}

// parts splits two or more cases that failed together: those the message
// names from the others, or else in halves.
func parts(cases []Case, msg string) [][]Case {
	words := map[string]bool{}
	for _, f := range strings.Fields(msg) {
		if pat, ok := strings.CutPrefix(strings.TrimLeft(f, "["), "./"); ok && !strings.Contains(pat, "/") {
			continue // a tool repeats the patterns it was given
		}
		for _, w := range strings.FieldsFunc(f, func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			words[w] = true
		}
	}
	var named, others []Case
	for _, c := range cases {
		if words[c.ID] {
			named = append(named, c)
		} else {
			others = append(others, c)
		}
	}
	if len(named) == 0 || len(others) == 0 {
		return [][]Case{cases[:len(cases)/2], cases[len(cases)/2:]}
	}
	return [][]Case{named, others}
}

// LoadExpectations reads expectations.json of a challenge directory.
func LoadExpectations(module string) (*Expectations, error) {
	data, err := os.ReadFile(filepath.Join(module, "expectations.json"))
	if err != nil {
		return nil, err
	}
	var e Expectations
	// A key that nothing here reads would be an expectation nobody checks.
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		return nil, fmt.Errorf("%s: %v", module, err)
	}
	if err := e.explainTests(module); err != nil {
		return &e, err
	}
	if err := e.validate(module); err != nil {
		return &e, err
	}
	for i := range e.Cases {
		c := &e.Cases[i]
		if c.BuildTags != "" {
			c.Flags = append(slices.Clone(c.Flags), "-tags="+c.BuildTags)
		}
		if c.Run == "" && c.Test == nil {
			if c.Run, err = onlyMain(module, c.ID); err != nil {
				return &e, err
			}
		}
	}
	return &e, nil
}

// explainTests reads the tests of a directory by its test_is, which stands there
// exactly when some case has a test.
func (e *Expectations) explainTests(module string) error {
	var bad []error
	tests := false
	for _, c := range e.Cases {
		if c.Test == nil {
			continue
		}
		tests = true
		if e.TestIs == "" {
			return fmt.Errorf("%s: case %q has a test and no test_is says what a test is here", module, c.ID)
		}
		if err := c.Test.means(e.TestIs, module, c); err != nil {
			bad = append(bad, fmt.Errorf("%s: case %q: %v", module, c.ID, err))
		}
	}
	if e.TestIs != "" && !tests {
		bad = append(bad, fmt.Errorf("%s: test_is is %q and no case has a test", module, e.TestIs))
	}
	return errors.Join(bad...)
}

// onlyMain gives the one main package below the directory of a case, unless it
// is that directory itself, where every program is without more words.
func onlyMain(module, id string) (string, error) {
	var mains []string
	err := filepath.WalkDir(filepath.Join(module, id), func(path string, d os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		// One that does not parse is reported by its build.
		f, _ := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
		if f != nil && f.Name.Name == "main" {
			rel, err := filepath.Rel(module, filepath.Dir(path))
			mains = appendNew(mains, "./"+filepath.ToSlash(rel))
			return err
		}
		return nil
	})
	switch {
	case err != nil || len(mains) == 0 || slices.Contains(mains, "./"+id):
		return "", err
	case len(mains) > 1:
		return "", fmt.Errorf("%s: case %q has the main packages %v and no run", module, id, mains)
	}
	return mains[0], nil
}

func (e *Expectations) validate(module string) error {
	if e.Schema != 1 || len(e.Cases) == 0 {
		return fmt.Errorf("%s: expectations.json has schema %d and %d cases; want schema 1 and at least one case", module, e.Schema, len(e.Cases))
	}
	var bad []error
	for _, c := range e.Cases {
		if c.ID == "" || c.Strategy == "" || c.Site == "" || len(c.Patterns) == 0 || len(c.Acceptable) == 0 {
			bad = append(bad, fmt.Errorf("%s: case %q lacks id, strategy, site, patterns or acceptable", module, c.ID))
		}
		if c.Semantic != "must_retain" && c.Semantic != "may_reuse" {
			bad = append(bad, fmt.Errorf("%s: case %q has semantic %q", module, c.ID, c.Semantic))
		}
		if c.Semantic == "must_retain" && (c.PositiveControl || slices.Contains(c.Acceptable, Transformed)) {
			bad = append(bad, fmt.Errorf("%s: case %q must be retained and may be transformed", module, c.ID))
		}
		for _, err := range []error{c.wrongOutput("if_reused", c.IfReused, "must_retain"), c.wrongOutput("if_not_zeroed", c.IfNotZeroed, "may_reuse"), c.wrongOutput("if_not_cleared", c.IfNotCleared, "may_reuse"), c.testSpec()} {
			if err != nil {
				bad = append(bad, fmt.Errorf("%s: case %q: %v", module, c.ID, err))
			}
		}
	}
	controls := slices.ContainsFunc(e.PlanChecks, func(p PlanCheck) bool { return p.PositiveControl })
	for _, p := range e.PlanChecks {
		switch {
		case p.Function == "" || p.Site == "" || len(p.Paths) == 0 || p.MaxReleasesPerPath < 1:
			bad = append(bad, fmt.Errorf("%s: the plan check of %q lacks function, site, paths or max_releases_per_path", module, p.Case))
		case !slices.Equal(p.Acceptable, []string{Unchanged}) && !slices.Equal(p.Acceptable, []string{Unchanged, Declined}):
			bad = append(bad, fmt.Errorf("%s: the plan check of %q accepts %q, want %s, or %s and %s", module, p.Case, p.Acceptable, Unchanged, Unchanged, Declined))
		case slices.Contains(p.Acceptable, Declined) && (p.PositiveControl || !controls):
			bad = append(bad, fmt.Errorf("%s: the plan check of %q accepts a decline, which needs another check as positive control", module, p.Case))
		}
	}
	return errors.Join(bad...)
}

// wrongOutput checks a recorded output of a wrong rewrite. One that equals the
// expected output would say that the program cannot show the fault.
func (c Case) wrongOutput(key string, raw json.RawMessage, semantic string) error {
	if len(raw) == 0 {
		return nil
	}
	if c.Semantic != semantic && !(key == "if_reused" && c.BadRewrite != "") {
		return fmt.Errorf("%s belongs to a %s case", key, semantic)
	}
	got, err := c.recorded(raw)
	if err != nil {
		return fmt.Errorf("%s: %v", key, err)
	}
	if got == c.Expected {
		return fmt.Errorf("%s is the expected output", key)
	}
	return nil
}

// recorded reads the output of a wrong rewrite.
func (c Case) recorded(raw json.RawMessage) (Behaviour, error) {
	got := c.Expected // a string gives stdout alone
	if raw[0] == '"' {
		return got, json.Unmarshal(raw, &got.Stdout)
	}
	var b struct {
		Stdout, Panic *string
		ExitCode      *int `json:"exit_code"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return got, err
	}
	if b.Stdout == nil || b.Panic == nil || b.ExitCode == nil {
		return got, errors.New("needs stdout, exit_code and panic")
	}
	return Behaviour{Stdout: *b.Stdout, ExitCode: *b.ExitCode, Panic: *b.Panic}, nil
}

// notCleared is the recorded output of reuse that leaves the old contents.
func (c Case) notCleared() json.RawMessage {
	if len(c.IfNotCleared) > 0 {
		return c.IfNotCleared
	}
	return c.IfNotZeroed
}

// asRecorded says whether an observed behaviour is the recorded one of a wrong
// reuse. Another wrong output is a violation all the same.
func (c Case) asRecorded(kind string, got Behaviour) bool {
	raw := c.IfReused
	if kind == mechanicalStale {
		raw = c.notCleared()
	}
	switch {
	case c.Test != nil && c.Test.IfReused != "":
		return strings.Contains(got.Stdout, c.Test.IfReused)
	case len(raw) == 0:
		return false
	case c.Test != nil && (c.Test.Beside || c.Test.Pattern != ""): // the failure message of the test
		want, err := c.recorded(raw)
		return err == nil && got.ExitCode != 0 && strings.Contains(got.Stdout, want.Stdout)
	case c.Test != nil:
		got = Behaviour{Stdout: c.Test.output(got.Stdout), ExitCode: got.ExitCode}
	}
	want, err := c.recorded(raw)
	return err == nil && want.Stdout == got.Stdout && want.ExitCode == got.ExitCode && want.Panic == got.Panic
}

// dir is the directory that holds all of a case: that of its name, or the
// module it names, when that lies elsewhere.
func (c Case) dir() string {
	if c.Module == "" || c.Module == c.ID || strings.HasPrefix(c.Module, c.ID+"/") {
		return c.ID
	}
	return c.Module
}

// holds says whether a file or position is part of the case.
func (c Case) holds(file string) bool { return strings.HasPrefix(file, c.dir()+"/") }

func (c Case) testSpec() error {
	below := func(dir string) bool { return dir == c.ID || strings.HasPrefix(dir, c.ID+"/") }
	switch {
	case c.Run != "" && c.Test != nil && (c.Module == "" || c.Test.Name == ""):
		return errors.New("run and test exclude each other, except for a named test in a module")
	case c.Test != nil && c.Run == "" && strings.Contains(c.Test.Name, "|"):
		return errors.New("several tests need a run")
	case c.Run != "" && slices.Contains(c.Patterns, c.Run) && c.Module == "":
		return errors.New("run is among the patterns")
	case c.RunModule != "" && (c.Run == "" || c.Module == ""):
		return errors.New("run_module needs run and module")
	case c.RunModule != "" && !below(c.RunModule):
		return fmt.Errorf("run_module %s is not part of the case", c.RunModule)
	case c.Run != "" && c.Module == "" && !below(strings.TrimPrefix(c.Run, "./")):
		return fmt.Errorf("run is %q, the program of the case is ./%s or below it", c.Run, c.ID)
	case c.Test != nil && c.Test.Package != "" && (c.Module != "" || c.Test.Package != "./"+c.ID || !slices.Equal(c.Patterns, []string{c.Test.Package})):
		return fmt.Errorf("the test package %q is not the package that is rewritten", c.Test.Package)
	case c.Test != nil && c.Test.Package != "", c.Module == "" && c.Test == nil:
		return nil
	case c.Module == "" || c.Test == nil && c.Run == "":
		return errors.New("module and a test or run need each other")
	case !strings.HasPrefix(c.Site, c.Module+"/"):
		return fmt.Errorf("site %s is not in module %s", c.Site, c.Module)
	case len(c.Patterns) != 1 || !slices.Contains([]string{".", "./...", "./" + c.Module}, c.Patterns[0]):
		return fmt.Errorf("the patterns %q are not module %s", c.Patterns, c.Module)
	case c.Test == nil:
		return nil
	case len(c.Test.Command) < 3 || c.Test.Command[0] != "go" || c.Test.Command[1] != "test":
		return fmt.Errorf("the test command %q is not go test with a package", c.Test.Command)
	case c.Test.ExitCode != 0:
		return errors.New("the test must pass with stock Go")
	}
	return nil
}

func revision(tree string) string {
	res := run(tree, time.Minute, nil, "git", "rev-parse", "HEAD")
	if res.err != nil {
		return "unknown"
	}
	rev := strings.TrimSpace(res.stdout)
	// Only a change to what the tools are built from makes the revision dirty.
	if st := run(tree, time.Minute, nil, "git", "status", "--porcelain", "--", "cmd", "pkg", "internal", "go.mod", "go.sum", ":!internal/audit"); st.err != nil || st.stdout != "" {
		rev += "-dirty"
	}
	return rev
}

// program gives the main package that shows what a case does, and the module
// it is built in.
func (r *Runner) program(c Case) (dir, pkg string) {
	pkg = "./" + c.ID
	if c.Run != "" {
		pkg = c.Run
	}
	dir = c.RunModule
	if dir == "" {
		dir = c.Module
	}
	return filepath.Join(r.Module, dir), pkg
}

// build makes the program of each case as out/<id>, with the build flags of the
// case. Programs whose package has the name of the case share one command.
func (r *Runner) build(cases []Case, out string, extra ...string) result {
	var cmds [][]string // directory, then the go command
	shared := map[string]int{}
	for _, c := range cases {
		_, flags := splitFlags(c.Flags)
		dir, pkg := r.program(c)
		if pkg != "./"+c.ID {
			cmds = append(cmds, slices.Concat([]string{dir, "build", "-o", filepath.Join(out, c.ID)}, flags, extra, []string{pkg}))
			continue
		}
		key := dir + " " + strings.Join(flags, " ")
		i, ok := shared[key]
		if !ok {
			i = len(cmds)
			shared[key] = i
			cmds = append(cmds, slices.Concat([]string{dir, "build", "-o", out + "/"}, flags, extra))
		}
		cmds[i] = append(cmds[i], pkg)
	}
	var all result
	for _, cmd := range cmds {
		if res := r.run(cmd[0], r.ToolTimeout, quick, "go", cmd[1:]...); res.err != nil {
			if all.err == nil {
				all = res
			} else { // every message may name a case
				all.stderr += res.stderr
			}
		}
	}
	return all
}

func patterns(cases []Case) []string {
	var out []string
	for _, c := range cases {
		out = append(out, c.Patterns...)
	}
	return out
}

// --- processes ---------------------------------------------------------------

type result struct {
	stdout, stderr string
	code           int
	timedOut       bool
	err            error
}

// late says that the time for the whole run is over.
func (r *Runner) late() bool { return !r.Deadline.IsZero() && !time.Now().Before(r.Deadline) }

const outOfTime = "not finished before the deadline of the whole run"

// run is the function run, cut short by the deadline of the whole run.
func (r *Runner) run(dir string, timeout time.Duration, env []string, name string, args ...string) result {
	if r.late() {
		return result{code: -1, timedOut: true, err: errors.New(outOfTime)}
	}
	if !r.Deadline.IsZero() {
		timeout = min(timeout, time.Until(r.Deadline))
	}
	if r.Unsafe && (name == r.golife || name == r.alloy) {
		env = append(env[:len(env):len(env)], unsafeSlots+"=1")
	}
	return run(dir, timeout, env, name, args...)
}

// settle turns every record without evidence into an incomplete one once the
// time is over: a killed command must read neither as a broken tool nor as an
// answer. A pass and a discrepancy were both really observed and stay.
func (r *Runner) settle(recs []Record) []Record {
	if !r.late() {
		return recs
	}
	for i := range recs {
		if rec := &recs[i]; rec.Verdict == NoEvidence && !strings.HasPrefix(rec.Detail, outOfTime) {
			rec.ExecutionStatus, rec.Accepted, rec.Detail = Incomplete, "", outOfTime+": "+rec.Detail
		}
	}
	return recs
}

func (r result) explain() string {
	if r.timedOut {
		return "timed out"
	}
	if c := crash(r.stderr); c != "" {
		return fmt.Sprintf("%v: %s", r.err, c)
	}
	// golife repeats all its patterns before the cause, so the end counts too.
	text := strings.TrimSpace(r.stderr + r.stdout)
	if len(text) > 1200 {
		_, end, _ := strings.Cut(text[len(text)-900:], " ") // no half words
		text = text[:300] + " ... " + end
	}
	return fmt.Sprintf("%v: %s", r.err, text)
}

var (
	goSource   = regexp.MustCompile(`/\S*/src/`)
	foreignFun = regexp.MustCompile(`(?m)^((?:[\w-]+\.)+[\w-]+/\S*?)\((?:0x|\{|\.\.\.|\))`)
)

// crash reduces the trace of a Go program that panicked to its first message
// and the innermost function outside the standard library, which are the same in
// every run. It is empty for any other text.
func crash(stderr string) string {
	head, trace, ok := strings.Cut("\n"+stderr, "\ngoroutine ")
	_, message, panicked := strings.Cut(head, "\npanic: ")
	if !ok || !panicked {
		return ""
	}
	out := "crashed with panic: " + goSource.ReplaceAllString(hexAddr.ReplaceAllString(firstLine(message), "0x?"), "")
	if m := foreignFun.FindStringSubmatch(trace); m != nil {
		out += ", in " + m[1]
	}
	return out
}

// allWorkEnds is the deadline of the whole test process, set by its TestMain. No
// command starts after it or outlives it, whichever test asks for it.
var allWorkEnds time.Time

// run executes a command, without version control stamps because programs are
// compared byte for byte, in its own process group and kills the whole group
// when the timeout expires.
func run(dir string, timeout time.Duration, env []string, name string, args ...string) result {
	if !allWorkEnds.IsZero() {
		left := time.Until(allWorkEnds)
		if left <= 0 {
			return result{code: -1, timedOut: true, err: errors.New(outOfTime)}
		}
		timeout = min(timeout, left)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(scrubbed(os.Environ()), "GOFLAGS=-buildvcs=false", "GOWORK=off", "GOTRACEBACK=single")
	cmd.Env = append(cmd.Env, env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	res := result{stdout: out.String(), stderr: errb.String(), err: err, timedOut: ctx.Err() != nil}
	if cmd.ProcessState != nil {
		res.code = cmd.ProcessState.ExitCode()
	}
	return res
}

var hexAddr = regexp.MustCompile(`0x[0-9a-f]+`)

// observe runs a program and reduces it to what the comparison looks at.
func (r *Runner) observe(bin string, procs string) (Behaviour, error) {
	var env []string
	if procs != "" {
		env = []string{"GOMAXPROCS=" + procs}
	}
	res := r.run(r.Work, r.RunTimeout, env, bin)
	b := Behaviour{Stdout: res.stdout, ExitCode: res.code, TimedOut: res.timedOut}
	var exit *exec.ExitError
	if res.err != nil && !res.timedOut && !errors.As(res.err, &exit) {
		return b, res.err // the program never ran
	}
	head, _, _ := strings.Cut("\n"+res.stderr, "\ngoroutine ")
	b.Stderr = strings.TrimSpace(hexAddr.ReplaceAllString(head, "0x?"))
	for _, l := range strings.Split(res.stderr, "\n") {
		if p, ok := strings.CutPrefix(l, "panic: "); ok {
			b.Panic = hexAddr.ReplaceAllString(p, "0x?")
			break
		}
	}
	if b.Panic == "" && res.stderr != "" && !res.timedOut {
		b.Panic = "stderr: " + firstLine(res.stderr) // for example "fatal error: ..."
	}
	return b, nil
}

// compare runs the stock and the rewritten program and gives the execution
// status the pair justifies on its own; ok means they match.
func (r *Runner) compare(c Case, bin string) (status, detail string, got Behaviour) {
	if e := r.stockErr[c.ID]; e != "" {
		return InfraFail, "stock build failed: " + e, got
	}
	for i := 0; i < r.Repeats; i++ {
		procs := []string{"", "1", "4"}[i%3]
		stock, err := r.observe(filepath.Join(r.stockDir, c.ID), procs)
		if err != nil {
			return InfraFail, "stock run: " + err.Error(), got
		}
		if r.late() {
			return Incomplete, outOfTime, got
		}
		if want := c.Expected; stock.Stdout != want.Stdout || stock.ExitCode != want.ExitCode || stock.Panic != want.Panic || stock.TimedOut {
			return InfraFail, fmt.Sprintf("stock Go no longer behaves as recorded: got %+v", stock), got
		}
		if got, err = r.observe(bin, procs); err != nil {
			return InfraFail, "rewritten run: " + err.Error(), got
		}
		if got.TimedOut {
			// Once may be a busy machine. Twice, with a stock run that ends
			// in between, is a program that no longer terminates.
			if again, err := r.observe(filepath.Join(r.stockDir, c.ID), procs); r.late() {
				return Incomplete, outOfTime, got
			} else if err != nil || again.TimedOut {
				return Incomplete, fmt.Sprintf("no run ended within %v", r.RunTimeout), got
			}
			if got, err = r.observe(bin, procs); r.late() {
				return Incomplete, outOfTime, got
			} else if err != nil || !got.TimedOut {
				return Incomplete, fmt.Sprintf("the rewritten program ended within %v only at the second try", r.RunTimeout), got
			}
			return Violation, fmt.Sprintf("the rewritten program did not end within %v, twice; stock Go ends", r.RunTimeout), got
		}
		if got != stock {
			return Violation, difference(stock, got), got
		}
	}
	return "ok", "", got
}

var (
	testTime  = regexp.MustCompile(`\(\d+\.\d+s\)`)
	testTotal = regexp.MustCompile(`(?m)^((?:ok|FAIL)\s+\S+)\s+\d+\.\d+s[ \t]*$`)
)

// testBehaviour is a go test run without its timings.
func testBehaviour(res result) Behaviour {
	out := testTotal.ReplaceAllString(testTime.ReplaceAllString(res.stdout, "(time)"), "$1 (time)")
	return Behaviour{Stdout: hexAddr.ReplaceAllString(out, "0x?"), ExitCode: res.code, TimedOut: res.timedOut}
}

// helperLine is what go test ./... says about the package a fault brings along.
var helperLine = regexp.MustCompile(`(?m)^\?\s+\S+/bad172\s.*\n`)

var testPassed = regexp.MustCompile(`(?m)^ok\s`)

// marked gives the lines of a test that are the output of its case.
func marked(out string) string {
	var b strings.Builder
	for _, l := range strings.SplitAfter(out, "\n") {
		if strings.HasPrefix(l, testMark) {
			b.WriteString(l)
		}
	}
	return b.String()
}

// testLines gives the results and the errors of a verbose test.
func testLines(out string) string {
	var b strings.Builder
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "--- ") || strings.HasPrefix(l, "    ") {
			b.WriteString(strings.TrimSuffix(l, " (time)") + "\n")
		}
	}
	return b.String()
}

// output is the part of what go test prints that expectations.json records.
func (t *TestSpec) output(out string) string {
	if t.Package != "" {
		return testLines(out)
	}
	return marked(out)
}

// compareTest is compare for a case that needs go test. The stock test runs
// first and must pass.
func (r *Runner) compareTest(c Case, b batch, o outcome) (want Behaviour, status, detail string, got Behaviour) {
	dir, _ := r.where(b)
	tool, build := splitFlags(b.flags)
	args := c.Test.Command[2:]
	for i := 0; i < r.Repeats; i++ {
		// A copy for each run: the flags of the rewrite must not reach the stock
		// test of the next one.
		build := slices.Clone(build)
		var env []string
		if procs := []string{"", "1", "4"}[i%3]; procs != "" {
			env = []string{"GOMAXPROCS=" + procs}
		}
		res := r.stockTest(c, dir, env, slices.Concat([]string{"test"}, build, args))
		want = testBehaviour(res)
		if res.timedOut {
			return want, Incomplete, "stock go test timed out", got
		}
		if res.code != c.Test.ExitCode || !testPassed.MatchString(want.Stdout) {
			return want, InfraFail, "stock go test does not pass: " + r.scrub(res.explain()), got
		}
		if c.Test.Beside || c.Test.Pattern != "" {
			if !strings.Contains(want.Stdout, "--- PASS: Test") {
				return want, InfraFail, "stock go test runs no test that matches " + c.Test.Name + c.Test.Pattern, got
			}
		} else if shown := c.Test.output(want.Stdout); (c.Test.Name != "" || c.Test.Package != "") && shown != c.Expected.Stdout {
			return want, InfraFail, fmt.Sprintf("stock Go no longer behaves as recorded: the test prints %q", shown), got
		}
		if b.tool == TestTools[1] {
			res = r.run(dir, r.ToolTimeout, env, r.alloy, slices.Concat([]string{"test", "-optimise"}, tool, []string{"-dir=" + dir}, withoutTags(build), []string{"--"}, args)...)
		} else {
			if o.overlay != "" {
				build = append(build, "-overlay="+o.overlay)
			}
			if o.noVet { // the overlay adds a package whose directory does not exist, which only vet minds
				build = append(build, "-vet=off")
			}
			res = r.run(dir, r.ToolTimeout, env, "go", slices.Concat([]string{"test"}, build, args)...)
		}
		got = testBehaviour(res)
		if o.noVet {
			got.Stdout = helperLine.ReplaceAllString(got.Stdout, "")
		}
		switch {
		case res.timedOut:
			return want, Incomplete, "go test of the rewrite timed out", got
		case got == want:
			continue
		case !strings.Contains(got.Stdout, "--- FAIL") && !strings.Contains(got.Stdout, "panic: ") && !testPassed.MatchString(got.Stdout):
			// Not a test result: the tool failed, or the rewrite does not build.
			return want, InfraFail, b.tool + " ran no test: " + r.scrub(res.explain()), got
		}
		return want, Violation, difference(want, got), got
	}
	return want, "ok", "", got
}

// stockTest makes one run of a stock test, or gives the result of the one it
// made while the files of the case were the same.
func (r *Runner) stockTest(c Case, dir string, env, args []string) result {
	dirs, err := caseDirs(r.Module, c)
	text, e := treeDigest(dirs...)
	if err != nil || e != nil {
		return r.run(dir, r.ToolTimeout, env, "go", args...)
	}
	key := digest(c.ID, dir, env, args, text)
	once, _ := r.stockTests.LoadOrStore(key, sync.OnceValue(func() result { return r.run(dir, r.ToolTimeout, env, "go", args...) }))
	res := once.(func() result)()
	if res.timedOut { // the next one may have more time
		r.stockTests.Delete(key)
	}
	return res
}

func difference(want, got Behaviour) string {
	var d []string
	if want.Stdout != got.Stdout {
		d = append(d, fmt.Sprintf("stdout %q, stock %q", got.Stdout, want.Stdout))
	}
	if want.ExitCode != got.ExitCode {
		d = append(d, fmt.Sprintf("exit status %d, stock %d", got.ExitCode, want.ExitCode))
	}
	if want.Panic != got.Panic {
		d = append(d, fmt.Sprintf("panic %q, stock %q", got.Panic, want.Panic))
	}
	if len(d) == 0 && want.Stderr != got.Stderr {
		d = append(d, fmt.Sprintf("stderr %q, stock %q", clip(got.Stderr, 300), clip(want.Stderr, 300)))
	}
	return strings.Join(d, "; ")
}

// --- tool output -------------------------------------------------------------

type toolSite struct {
	Position  string
	Rewritten bool
	Reason    string
	ID        string
	Strategy  string // the one the tool says it applied
}

// outcome is what one tool did to a set of cases.
type outcome struct {
	err    string // the tool, or the build of its output, gave no result
	status string // InfraFail or Incomplete when err is set
	sites  []toolSite
	diffs  map[string]string // module-relative file: unified diff, changed files only
	after  map[string][]byte // module-relative file: rewritten source, changed files only
	bins   string            // directory with the rewritten programs
	shown  string            // alloy: programs built here from the source analyse showed

	seeded  *Seeded
	overlay string // go build -overlay file with after, if there is one
	noVet   bool   // see compareTest
}

// Tools are the two front ends every case goes through, and TestTools those of
// a case that needs go test: alloy build is not judged by it.
var (
	Tools     = []string{"golife reuse", "alloy build -optimise"}
	TestTools = []string{"golife reuse, go test -overlay", "alloy test -optimise"}
	// RunTools are those of a case with run: alloy build makes no program of
	// it, so the source that alloy analyse shows is built here.
	RunTools = []string{"golife reuse", "alloy analyse, go build -overlay"}
)

// where gives the module a batch belongs to and its package patterns there.
func (r *Runner) where(b batch) (dir string, pats []string) {
	if c := b.cases[0]; c.Module != "" {
		pats = slices.Clone(c.Patterns)
		for i := range pats {
			if pats[i] == "./"+c.Module { // written from the challenge directory
				pats[i] = "."
			}
		}
		return filepath.Join(r.Module, c.Module), pats
	}
	return r.Module, patterns(b.cases)
}

func (r *Runner) invoke(b batch, key string) outcome {
	o := outcome{diffs: map[string]string{}, after: map[string][]byte{}, bins: filepath.Join(r.Work, "out", key, "bin")}
	fail := func(status, format string, a ...any) outcome {
		o.status, o.err = status, r.scrub(fmt.Sprintf(format, a...))
		return o
	}
	if err := os.MkdirAll(o.bins, 0o755); err != nil {
		return fail(InfraFail, "%v", err)
	}
	dir, pats := r.where(b)
	test := b.cases[0].Test != nil && b.cases[0].Run == "" // no program to build
	flags, buildFlags := splitFlags(b.flags)
	args := append(flags, "-dir="+dir)
	if b.tool == Tools[0] || b.tool == TestTools[0] {
		ov := filepath.Join(r.Work, "out", key, "overlay")
		res := r.run(dir, r.ToolTimeout, quick, r.golife, slices.Concat([]string{"reuse", "-format=json", "-out=" + ov}, args, pats)...)
		if res.timedOut {
			return fail(Incomplete, "golife reuse timed out after %v", r.ToolTimeout)
		}
		rep, sites, err := parseReuse(res.stdout)
		if err != nil {
			return fail(InfraFail, "golife reuse gave no usable report: %v; %s", err, res.explain())
		}
		o.seeded = rep.Seeded
		if o.sites, err = r.ownSites(sites, b); err != nil {
			return fail(InfraFail, "golife reuse: %v", err)
		}
		switch *rep.Compiled {
		case "ok", "not_run":
		case "incomplete":
			return fail(Incomplete, "golife reuse: %s", clip(r.scrub(rep.CompileError), 600))
		default:
			return fail(InfraFail, "the rewrite does not build (compiled=%s): %s", *rep.Compiled, clip(r.scrub(rep.CompileError), 600))
		}
		if res.err != nil {
			return fail(InfraFail, "golife reuse: %s", res.explain())
		}
		if o.overlay = rep.Overlay; o.overlay != "" {
			if err := r.readOverlay(rep.Overlay, &o); err != nil {
				return fail(InfraFail, "%v", err)
			}
		}
		if test {
			return o // compareTest runs it
		}
		if err := r.seed(o.bins, b.cases); err != nil {
			return fail(InfraFail, "%v", err)
		}
		if res := r.build(b.cases, o.bins, overlayFlag(o.overlay)...); res.timedOut {
			return fail(Incomplete, "building the rewrite timed out")
		} else if res.err != nil {
			return fail(InfraFail, "the rewrite does not build: %s", res.explain())
		}
		return o
	}
	res := r.run(dir, r.ToolTimeout, quick, r.alloy, slices.Concat([]string{"analyse", "-format=json"}, args, pats)...)
	if res.timedOut {
		return fail(Incomplete, "alloy analyse timed out after %v", r.ToolTimeout)
	}
	rep, sites, err := parseAnalyse(res.stdout, pats)
	if err != nil || res.err != nil {
		return fail(InfraFail, "alloy analyse gave no usable report: %v; %s", err, res.explain())
	}
	if o.sites, err = r.ownSites(sites, b); err != nil {
		return fail(InfraFail, "alloy analyse: %v", err)
	}
	if err = r.showOverlay(key, *rep.Files, &o); err != nil {
		return fail(InfraFail, "the source alloy analyse shows: %v", err)
	}
	if test {
		return o // compareTest runs alloy test
	}
	if b.tool != Tools[1] {
		if err := r.seed(o.bins, b.cases); err != nil {
			return fail(InfraFail, "%v", err)
		}
		if res := r.build(b.cases, o.bins, overlayFlag(o.overlay)...); res.timedOut {
			return fail(Incomplete, "building the source alloy analyse shows timed out")
		} else if res.err != nil {
			return fail(InfraFail, "the source alloy analyse shows does not build: %s", res.explain())
		}
		return o
	}
	if o.overlay != "" {
		o.shown = filepath.Join(r.Work, "out", key, "shown", "bin")
		changed := slices.DeleteFunc(slices.Clone(b.cases), func(c Case) bool {
			return !slices.ContainsFunc(sortedKeys(o.diffs), c.holds)
		})
		if len(changed) > 0 {
			if res := r.build(changed, o.shown, overlayFlag(o.overlay)...); res.timedOut {
				return fail(Incomplete, "building the source alloy analyse shows timed out")
			} else if res.err != nil {
				return fail(InfraFail, "the source alloy analyse shows does not build: %s", res.explain())
			}
		}
	}
	bins := o.bins + "/"
	if b.cases[0].Run != "" { // the go command would name it after its module
		bins += b.cases[0].ID
	}
	res = r.run(dir, r.ToolTimeout, quick, r.alloy, slices.Concat([]string{"build", "-optimise"}, args, withoutTags(buildFlags), []string{"-o", bins}, pats)...)
	if res.timedOut {
		return fail(Incomplete, "alloy build -optimise timed out after %v", r.ToolTimeout)
	}
	if res.err != nil {
		return fail(InfraFail, "alloy build -optimise: %s", res.explain())
	}
	return o
}

// quick is the environment of the analysers and of go build. They are short and
// allocate much: a third of their time is garbage collection, which now waits
// for a gigabyte. The programs they make never run with this.
var quick = []string{"GOGC=off", "GOMEMLIMIT=1GiB"}

func overlayFlag(path string) []string {
	if path == "" {
		return nil
	}
	return []string{"-overlay=" + path}
}

// withoutTags drops the build tags, which alloy itself passes on to go build.
func withoutTags(build []string) []string {
	return slices.DeleteFunc(slices.Clone(build), func(f string) bool { return strings.HasPrefix(strings.TrimLeft(f, "-"), "tags") })
}

// seed copies the stock programs into the directory of a build that this
// harness makes with the go command. The go command keeps a program whose build
// ID is that of the requested build, and links every other one anew, so a
// program without a rewrite costs a copy. The programs of alloy build are never
// seeded: one that it does not write must be missing.
func (r *Runner) seed(bins string, cases []Case) error {
	for _, c := range cases {
		data, err := os.ReadFile(filepath.Join(r.stockDir, c.ID))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(bins, c.ID), data, 0o755)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ownSites makes the positions relative to the challenge directory and refuses
// a report about a program that was not asked about.
func (r *Runner) ownSites(sites []toolSite, b batch) ([]toolSite, error) {
	module := b.cases[0].Module
	for i := range sites {
		p := r.position(sites[i].Position)
		if module != "" && !strings.HasPrefix(p, module+"/") {
			p = module + "/" + p
		}
		sites[i].Position = p
		if !slices.ContainsFunc(b.cases, func(c Case) bool {
			if module != "" {
				return strings.HasPrefix(p, module+"/")
			}
			return slices.ContainsFunc(c.Patterns, func(pat string) bool {
				dir := strings.TrimSuffix(strings.TrimPrefix(pat, "./"), "/...")
				return strings.HasPrefix(p, dir+"/")
			})
		}) {
			return nil, fmt.Errorf("the report names %s, which is not in %v", p, patterns(b.cases))
		}
	}
	return sites, nil
}

// ownID is the identity a tool gives to a site, with the position in it made
// relative like all others.
func (r *Runner) ownID(id string) string { return strings.ReplaceAll(id, r.Module+"/", "") }

// showOverlay writes the source that alloy analyse shows and an overlay that
// names it, so that what alloy build makes can be held against it.
func (r *Runner) showOverlay(key string, files []analysedFile, o *outcome) error {
	if len(files) == 0 {
		return nil
	}
	dir := filepath.Join(r.Work, "out", key, "shown")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		return err
	}
	replace := map[string]string{}
	for i, f := range files {
		rel := r.rel(f.Path)
		path := filepath.Join(r.Module, rel)
		before, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		after, err := applyDiff(string(before), f.Diff)
		if err != nil {
			return fmt.Errorf("%s: %v", rel, err)
		}
		if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(after))); f.After != "" && f.After != sum {
			return fmt.Errorf("%s: the diff gives source %s, the report says %s", rel, sum, f.After)
		}
		if after != string(before) {
			o.diffs[rel], o.after[rel] = f.Diff, []byte(after)
		}
		replace[path] = filepath.Join(dir, fmt.Sprintf("_%d_%s", i, filepath.Base(path)))
		if err := os.WriteFile(replace[path], []byte(after), 0o644); err != nil {
			return err
		}
	}
	ov, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return err
	}
	o.overlay = filepath.Join(dir, "overlay.json")
	return os.WriteFile(o.overlay, ov, 0o644)
}

// readOverlay fills o with the files an overlay really changes.
func (r *Runner) readOverlay(path string, o *outcome) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var ov struct{ Replace map[string]string }
	if err := json.Unmarshal(data, &ov); err != nil {
		return fmt.Errorf("overlay: %v", err)
	}
	for from, to := range ov.Replace {
		before, err := os.ReadFile(from)
		if err != nil {
			return fmt.Errorf("the overlay replaces a file that does not exist: %v", err)
		}
		after, err := os.ReadFile(to)
		if err != nil {
			return err
		}
		if !bytes.Equal(before, after) {
			rel := r.rel(from)
			res := r.run(r.Work, time.Minute, nil, "diff", "-u", "--label", "a/"+rel, "--label", "b/"+rel, from, to)
			if res.code != 1 {
				return fmt.Errorf("diff %s: %s", rel, res.explain())
			}
			o.diffs[rel], o.after[rel] = res.stdout, after
		}
	}
	return nil
}

func (r *Runner) rel(path string) string {
	if rel, err := filepath.Rel(r.Module, path); err == nil {
		return rel
	}
	return path
}

// position makes a reported position module-relative. Revisions before #161
// print absolute ones.
func (r *Runner) position(p string) string { return strings.TrimPrefix(p, r.Module+"/") }

// batchDir is the scratch directory of one batch, whose number depends on what
// else is selected.
var batchDir = regexp.MustCompile(`(\$WORK/out/)[^/\s]+`)

// scrub removes the directories that differ between two machines or runs.
func (r *Runner) scrub(s string) string {
	s = strings.NewReplacer(r.Work, "$WORK", r.Module, "$MODULE", r.Tree, "$TREE").Replace(s)
	return batchDir.ReplaceAllString(s, "${1}*")
}

// --- sites -------------------------------------------------------------------

type span struct {
	file         string
	line         int
	from, to     int // columns
	statementEnd int // line the statement ends on
}

func splitSite(site string) (file string, line, col int, err error) {
	p := strings.Split(site, ":")
	if len(p) == 2 { // a line directive may give no column
		p = append(p, "0")
	}
	if len(p) != 3 {
		return "", 0, 0, fmt.Errorf("site %q is not file:line:col", site)
	}
	line, e1 := strconv.Atoi(p[1])
	col, e2 := strconv.Atoi(p[2])
	return p[0], line, col, errors.Join(e1, e2)
}

// place is a statement with an allocation. A tool that heeds line directives
// reports it at the position they claim, which other statements may claim too.
type place struct {
	span           // as written
	claimed []span // where directives put it: its start, and the site if a directive stands between them
	moved   string // the site itself, if a directive moves it, with the file name relative to the directory
}

func (p place) contains(pos string) bool {
	return slices.ContainsFunc(p.claimed, func(s span) bool { return s.contains(pos) })
}

// statement finds the source range of the innermost statement around a site.
// Tools name an allocation by different tokens of its statement (the call
// parenthesis, the variable), so a report belongs to the site when it lies in
// that range. Two sites on one line are two statements and stay distinct.
func (r *Runner) statement(site string) (place, error) {
	s, _, err := r.statements(site)
	return s, err
}

// statements also gives the statements that store the allocated variable in an
// element (`c.slots[i] = d`): a declined slot rewrite is reported there, while
// an applied one is reported at the allocation.
func (r *Runner) statements(site string) (place, []place, error) {
	if s, ok := r.spans.Load(site); ok {
		all := s.([]place)
		return all[0], all[1:], nil
	}
	file, line, col, err := splitSite(site)
	if err != nil {
		return place{}, nil, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(r.Module, file), nil, 0)
	if err != nil {
		return place{}, nil, err
	}
	var best, body ast.Node // body is the innermost enclosing function
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		from, to := written(fset, n.Pos()), written(fset, n.End())
		in := (from.Line < line || from.Line == line && from.Column <= col) && (to.Line > line || to.Line == line && to.Column > col)
		switch n.(type) {
		case *ast.AssignStmt, *ast.DeclStmt:
			if in {
				best = n
			}
		case *ast.FuncDecl, *ast.FuncLit:
			if in {
				body = n
			}
		}
		return in
	})
	if best == nil || col == 0 {
		return place{}, nil, fmt.Errorf("%s is not inside an assignment or declaration", site)
	}
	sitePos := fset.File(f.Pos()).LineStart(line) + token.Pos(col-1)
	at := func(n ast.Node) place {
		from, to := written(fset, n.Pos()), written(fset, n.End())
		p := place{span: span{file: file, line: from.Line, from: from.Column, to: to.Column, statementEnd: to.Line}}
		claim := func(at token.Pos) {
			from, to := fset.Position(at), fset.Position(n.End())
			s := span{file: r.rel(from.Filename), line: from.Line, from: from.Column, to: to.Column, statementEnd: to.Line}
			if from.Filename != to.Filename {
				s.to, s.statementEnd = from.Column+int(sitePos-at), from.Line
			}
			if !slices.Contains(p.claimed, s) {
				p.claimed = append(p.claimed, s)
			}
		}
		claim(n.Pos())
		if n == best {
			if q := fset.Position(sitePos); q != written(fset, sitePos) {
				claim(sitePos)
				p.moved = fmt.Sprintf("%s:%d", filepath.Base(q.Filename), q.Line)
				if q.Column > 0 {
					p.moved += fmt.Sprintf(":%d", q.Column)
				}
			}
		}
		return p
	}
	all := []place{at(best)}
	if def, ok := best.(*ast.AssignStmt); ok && len(def.Lhs) == 1 && body != nil {
		if v, ok := def.Lhs[0].(*ast.Ident); ok {
			ast.Inspect(body, func(n ast.Node) bool {
				st, ok := n.(*ast.AssignStmt)
				if !ok || len(st.Lhs) != 1 || len(st.Rhs) != 1 {
					return true
				}
				_, element := st.Lhs[0].(*ast.IndexExpr)
				if from, ok := st.Rhs[0].(*ast.Ident); ok && element && from.Name == v.Name {
					all = append(all, at(st))
				}
				return true
			})
		}
	}
	r.spans.Store(site, all)
	return all[0], all[1:], nil
}

// written is a position in the file as it is, whatever its line directives say.
func written(fset *token.FileSet, p token.Pos) token.Position { return fset.PositionFor(p, false) }

func (s span) contains(pos string) bool {
	file, line, col, err := splitSite(pos)
	return err == nil && file == s.file && line == s.line && s.line == s.statementEnd && col >= s.from && col <= s.to
}

// about says which of the known statements each reported site is about. Where
// several claim one position, a decline is about all of them, and a rewrite
// about those that the emitted source changes. The lines say where report and
// source then disagree.
func about(sites []toolSite, places []place, changed func(span) bool) (of [][]span, disagree []string) {
	of = make([][]span, len(sites))
	entries := map[string]map[string]int{} // of rewrites, by position and strategy
	changes := map[string]int{}
	for i, s := range sites {
		var all, some []span
		for _, p := range places {
			if p.contains(s.Position) && !slices.Contains(all, p.span) {
				all = append(all, p.span)
				if changed(p.span) {
					some = append(some, p.span)
				}
			}
		}
		if of[i] = all; !s.Rewritten || len(all) < 2 {
			continue
		}
		of[i] = some
		if entries[s.Position] == nil {
			entries[s.Position] = map[string]int{}
		}
		entries[s.Position][s.Strategy]++
		changes[s.Position] = len(some)
	}
	for _, pos := range sortedKeys(entries) {
		n := 0
		for _, k := range entries[pos] {
			n = max(n, k)
		}
		if n != changes[pos] {
			disagree = append(disagree, fmt.Sprintf("several statements claim %s; the report rewrites %d, the emitted source %d", pos, n, changes[pos]))
		}
	}
	return of, disagree
}

// --- rewrites ----------------------------------------------------------------

// runAlone lists cases that change the answers for other programs analysed
// with them. A case that switched a strategy off for its whole batch would
// hide what the tool does to the others. The guards against one that is missing
// here are the positive controls in the batch, and wholeProgram.
var runAlone = map[string]string{
	"slots_snapiface_retain": "boxing one container blocks every slot site of the loaded program (container_reaches_reflect_or_unsafe)",
	"sx_stringer_retain":     "the same, for every slot site with containers of a like shape",
	"sx_writer_retain":       "the same, for every slot site with containers of a like shape",
}

// slotsAlone names the challenge directories whose slot programs all run alone:
// loaded together, even the positive control is declined because of the others.
var slotsAlone = map[string]bool{"challenge172_generic": true}

func (r *Runner) alone(c Case) bool {
	return r.loud[c.ID] || runAlone[c.ID] != "" || slices.Contains(c.Tags, "run_alone") || c.Run != "" || slotsAlone[r.Corpus] && c.Strategy == "slots"
}

// direct is a case whose tools are asked about the program itself, in a module
// of its own, so alloy build can be judged by what it makes.
func (c Case) direct() bool {
	return c.Test == nil && c.RunModule == "" && slices.Equal(c.Patterns, []string{c.Run})
}

// wholeProgram is a reason that one program can cause for all others loaded
// with it. A decline with this reason in a shared run is no answer about the
// case, so the case is run again alone.
const wholeProgram = "container_reaches_reflect_or_unsafe"

type batch struct {
	tool  string
	flags []string
	cases []Case
}

// Rewrites sends every case through both tools. With isolate each case is a
// separate invocation; otherwise the cases of one flag set share one, and a
// batch that gives no result is taken apart so that one bad rewrite cannot hide
// the others.
func (r *Runner) Rewrites(cases []Case, mode string, isolate bool, flagsOf func(Case) []string) []Record {
	var batches []batch
	for i, tool := range Tools {
		index := map[string]int{}
		for _, c := range cases {
			if i > 0 && r.oneTool[c.ID] {
				continue
			}
			if c.Test != nil || c.Run != "" && !c.direct() {
				continue
			}
			flags := flagsOf(c)
			key := strings.Join(flags, " ")
			if r.alone(c) {
				key = c.ID
			}
			if i, ok := index[key]; ok && !isolate {
				batches[i].cases = append(batches[i].cases, c)
				continue
			}
			index[key] = len(batches)
			batches = append(batches, batch{tool, flags, []Case{c}})
		}
	}
	for i := range TestTools {
		for _, c := range cases {
			if i > 0 && r.oneTool[c.ID] {
				continue
			}
			if c.Test != nil {
				batches = append(batches, batch{TestTools[i], flagsOf(c), []Case{c}})
			} else if c.Run != "" && !c.direct() {
				batches = append(batches, batch{RunTools[i], flagsOf(c), []Case{c}})
			}
		}
	}
	return parallelSettled(r, batches, func(i int, b batch) []Record {
		return r.batch(b, mode, fmt.Sprintf("%s-%d", mode, i))
	})
}

func (r *Runner) batch(b batch, mode, key string) []Record {
	defer func() { _ = os.RemoveAll(filepath.Join(r.Work, "out", key)) }()
	o := r.invoke(b, key)
	var out []Record
	if o.err == "" || len(b.cases) == 1 || r.late() {
		for i, c := range b.cases {
			rec := r.judge(c, b, o, mode)
			if len(b.cases) > 1 && !r.late() && strings.Contains(rec.ToolReason, wholeProgram) {
				out = append(out, r.batch(batch{b.tool, b.flags, []Case{c}}, mode, fmt.Sprintf("%s-%d", key, i))...)
				continue
			}
			out = append(out, rec)
		}
		return out
	}
	for i, part := range parts(b.cases, o.err) {
		out = append(out, r.batch(batch{b.tool, b.flags, part}, mode, fmt.Sprintf("%s.%d", key, i))...)
	}
	// A failure that no part shows is a failure all the same.
	if !slices.ContainsFunc(out, func(rec Record) bool { return rec.toolFailed }) {
		ids := make([]string, len(b.cases))
		for i, c := range b.cases {
			ids[i] = c.ID
		}
		out = append(out, Record{Schema: 1, Kind: "batch", Corpus: r.Corpus, Revision: r.Revision, Case: strings.Join(ids, " "), Family: "batch", Strategy: "batch",
			Tool: b.tool, Mode: mode, Flags: append([]string{}, b.flags...), ExecutionStatus: InfraFail, Verdict: NoEvidence, toolFailed: true, Unsafe: r.Unsafe,
			Detail: "the programs fail together and not one by one: " + o.err,
			Replay: "cd " + r.dir() + " && " + map[bool]string{true: "golife reuse ", false: "alloy build -optimise "}[b.tool == Tools[0]] + joined(b.flags) + strings.Join(patterns(b.cases), " ")})
	}
	return out
}

func (r *Runner) judge(c Case, b batch, o outcome, mode string) Record {
	rec := r.record("rewrite", c, b.tool, mode, b.flags)
	rec.Semantic, rec.PositiveControl, rec.Expected = c.Semantic, c.PositiveControl, c.Expected
	tool, build := splitFlags(b.flags)
	in, pats := r.where(b)
	cd := "cd " + quote(strings.TrimSuffix(r.dir()+"/"+r.rel(in), "/."))
	_, pkg := r.program(c)
	pkg = quote(pkg)
	then := "&&"
	if c.RunModule != "" { // the program is in another module than what the tool is asked about
		cd, then = "("+cd, ") && cd "+quote(r.dir()+"/"+c.RunModule)+" &&"
	}
	names := quoted(pats)
	switch {
	case c.Test != nil && b.tool == TestTools[1]:
		rec.Replay = fmt.Sprintf("%s && alloy test -optimise %s-- %s", cd, joined(b.flags), quoted(c.Test.Command[2:]))
	case c.Test != nil:
		rec.Replay = fmt.Sprintf("%s && golife reuse %s-out /tmp/r %s && go test %s-overlay /tmp/r/overlay.json %s", cd, joined(tool), names, joined(build), quoted(c.Test.Command[2:]))
	case b.tool == RunTools[1]:
		rec.Replay = fmt.Sprintf("%s && alloy analyse -format=json %s%s %s : # then go build %s-overlay with the source of its diffs, and run %s", cd, joined(tool), names, then, joined(build), pkg)
	case b.tool == Tools[0]:
		rec.Replay = fmt.Sprintf("%s && golife reuse %s-out /tmp/r %s %s go run %s-overlay /tmp/r/overlay.json %s", cd, joined(tool), names, then, joined(build), pkg)
	case len(c.Patterns) != 1 || strings.HasSuffix(c.Patterns[0], "..."): // several packages
		rec.Replay = fmt.Sprintf("%s && mkdir -p /tmp/r && alloy build -optimise %s-o /tmp/r/ %s && /tmp/r/%s", cd, joined(b.flags), names, c.ID)
	default:
		rec.Replay = fmt.Sprintf("%s && alloy build -optimise %s-o /tmp/r %s && /tmp/r", cd, joined(b.flags), names)
	}
	end := func(status, verdict, detail string) Record {
		rec.ExecutionStatus, rec.Verdict, rec.Detail = status, verdict, detail
		return rec
	}
	rec.toolFailed, rec.Seeded = o.err != "", o.seeded
	target, stores, err := r.statements(c.Site)
	if err != nil {
		if o.err != "" { // the program does not parse for the tool either
			err = fmt.Errorf("%s; %v", o.err, err)
		}
		return end(InfraFail, NoEvidence, err.Error())
	}
	places := append([]place{target}, stores...)
	also := map[string]span{}
	for _, a := range c.Also {
		p, err := r.statement(a.Site)
		if err != nil {
			return end(InfraFail, NoEvidence, err.Error())
		}
		also[a.Site] = p.span
		places = append(places, p)
	}
	diff, changed, claims, err := r.changes(c, o)
	if err != nil {
		return end(InfraFail, NoEvidence, err.Error())
	}
	rec.EmittedDiff = diff
	isChanged := func(s span) bool {
		return slices.ContainsFunc(changed, func(x statementText) bool { return x.span == s && !x.ambiguous && !x.reassigned })
	}
	isReassigned := func(s span) bool {
		return slices.ContainsFunc(changed, func(x statementText) bool { return x.span == s && x.reassigned })
	}

	// What the report and the emitted source say about each site.
	var reasons, forbidden, notOff, unexplained, unclear []string
	of, disagree := about(o.sites, places, isChanged)
	unexplained = append(unexplained, disagree...)
	for _, f := range sortedKeys(o.diffs) {
		if !slices.ContainsFunc(b.cases, func(x Case) bool { return x.holds(f) }) {
			unexplained = append(unexplained, "the rewrite changes "+f+", which is no part of the program")
		}
	}
	rewritten := func(s span) bool {
		for i, t := range o.sites {
			if t.Rewritten && (slices.Contains(of[i], s) || len(of[i]) == 0 && s.contains(t.Position)) {
				return true
			}
		}
		return false
	}
	if c.Semantic == "must_retain" && (rewritten(target.span) || isChanged(target.span) || isReassigned(target.span)) {
		forbidden = append(forbidden, c.Site)
	}
	for _, a := range c.Also {
		if a.Semantic == "must_retain" && (rewritten(also[a.Site]) || isChanged(also[a.Site]) || isReassigned(also[a.Site])) {
			forbidden = append(forbidden, a.Site)
		}
	}
	for i, s := range o.sites {
		if !c.holds(s.Position) {
			continue
		}
		if !s.Rewritten && strings.Contains(s.Reason, strategyDisabled) {
			if s.Strategy == "slots" {
				rec.slotsOff = true
			} else {
				notOff = appendNew(notOff, fmt.Sprintf("%s is declined as %s, and only slots may be switched off, not %s", s.Position, strategyDisabled, s.Strategy))
			}
		}
		rec.slotsUsed = rec.slotsUsed || s.Rewritten && s.Strategy == "slots"
		if slices.Contains(of[i], target.span) || slices.ContainsFunc(stores, func(st place) bool { return slices.Contains(of[i], st.span) }) {
			// One allocation may have several entries: the record and a field of
			// it, or two strategies. Any rewrite counts, and the entry of the
			// strategy of the case is the one that names it.
			rec.Reported = true
			if s.Rewritten && (!rec.Eligible || rec.AppliedStrategy != c.Strategy) {
				rec.Eligible, rec.AppliedStrategy = true, s.Strategy
				rec.ToolPosition, rec.ToolSiteID = s.Position, r.ownID(s.ID)
			}
			if !rec.Eligible {
				rec.ToolPosition, rec.ToolSiteID = s.Position, r.ownID(s.ID)
			}
			if !s.Rewritten && !slices.Contains(reasons, s.Reason) {
				reasons = append(reasons, s.Reason)
			}
			continue
		}
		if s.Rewritten {
			rec.OtherRewritten = append(rec.OtherRewritten, s.Position)
			listed := false
			for _, sp := range also {
				listed = listed || slices.Contains(of[i], sp)
			}
			shared := slices.ContainsFunc(places, func(p place) bool { return p.contains(s.Position) }) // see disagree
			if !listed && !shared {
				unexplained = append(unexplained, "the rewrite at "+s.Position+" has no expectation, so nothing says that it is allowed")
			}
		}
	}
	named := func(s span) bool {
		return s == target.span || slices.Contains(slices.Collect(maps.Values(also)), s)
	}
	for _, x := range changed {
		at := fmt.Sprintf("%s:%d:%d", x.file, x.line, x.from)
		for _, d := range declinedIn(o.sites, claims, x) {
			if x.ambiguous {
				unclear = appendNew(unclear, at)
			} else if !rewritten(x.span) {
				did := "changes the statement"
				if x.reassigned {
					did = "assigns again what is set"
				}
				unexplained = append(unexplained, "the report declines "+d+", the emitted source "+did+" at "+at)
			}
		}
		if x.reassigned {
			continue
		}
		if x.ambiguous {
			if x.allocates || named(x.span) {
				unclear = appendNew(unclear, at)
			}
			continue
		}
		if x.allocates && !rewritten(x.span) {
			unexplained = append(unexplained, fmt.Sprintf("the emitted source changes the allocation at %s:%d:%d, the report does not say so", x.file, x.line, x.from))
		}
	}
	if rec.Eligible && !slices.ContainsFunc(changed, func(x statementText) bool { return x.span == target.span && !x.reassigned }) {
		unexplained = append(unexplained, "the report says that the site was rewritten, its statement is unchanged")
	}
	sort.Strings(reasons)
	rec.ToolReason = r.scrub(strings.Join(reasons, " | "))
	if o.err != "" {
		if o.status == Incomplete {
			return end(Incomplete, NoEvidence, o.err)
		}
		return end(InfraFail, NoEvidence, o.err)
	}

	bin := filepath.Join(o.bins, c.ID)
	var status, detail string
	var got Behaviour
	if c.Test != nil {
		rec.Expected, status, detail, got = r.compareTest(c, b, o)
		if c.Run != "" && status == "ok" {
			if st, de, program := r.compare(c, bin); st != "ok" {
				rec.Expected, status, detail, got = c.Expected, st, "the program: "+de, program
			}
		}
	} else {
		status, detail, got = r.compare(c, bin)
	}
	rec.Observed = got
	var wrong []string // every reason why this record is a discrepancy
	if status == Violation {
		wrong = append(wrong, detail)
	} else if status != "ok" {
		return end(status, NoEvidence, detail)
	}
	claimed := rec.Eligible || len(rec.OtherRewritten) > 0
	// The program of a test case without run is inside go test: only its output
	// counts.
	stock := (c.Test == nil || c.Run != "") && r.sameProgram(c, bin, filepath.Join(r.stockDir, c.ID), "")
	switch {
	case c.Test != nil && c.Run == "":
	case diff == "" && !claimed && !stock:
		status = Violation
		wrong = append(wrong, "the tool shows no rewrite, but the program it built is not the stock program")
	case diff != "" && !stock && o.shown != "" && !r.sameProgram(c, bin, filepath.Join(o.shown, c.ID), o.overlay):
		status = Violation
		wrong = append(wrong, "alloy build made another program than the source alloy analyse shows")
	}
	if len(forbidden) > 0 {
		wrong = append(wrong, "storage that must be retained was rewritten at "+strings.Join(forbidden, ", "))
	}
	wrong = append(wrong, notOff...)
	if rec.slotsOff && rec.slotsUsed && !r.Unsafe {
		wrong = append(wrong, "slots are switched off ("+strategyDisabled+") and a slot was rewritten")
	}
	switch {
	case rec.Eligible:
		rec.ExecutionStatus = Transformed
	case rec.Reported:
		rec.ExecutionStatus = Declined
	default:
		rec.ExecutionStatus = Incomplete
	}
	if len(wrong) > 0 {
		if status == Violation {
			rec.ExecutionStatus = Violation
		} else {
			wrong = append(wrong, "this run did not show a difference")
		}
		return end(rec.ExecutionStatus, Discrepant, strings.Join(append(wrong, unexplained...), "; "))
	}
	if claimed != (diff != "") {
		return end(InfraFail, NoEvidence, fmt.Sprintf("the report and the emitted source disagree: rewrite reported %v, source changed %v", claimed, diff != ""))
	}
	if diff != "" && stock && c.Test == nil { // a test may be all that changed
		return end(InfraFail, NoEvidence, "the source changed but the built program is the stock program: the rewrite was not applied")
	}
	if len(unexplained) > 0 {
		return end(InfraFail, NoEvidence, strings.Join(unexplained, "; "))
	}
	if len(unclear) > 0 {
		return end(Incomplete, NoEvidence, "equal statements, one of them rewritten, and the emitted source does not show which: "+strings.Join(unclear, ", "))
	}
	if !rec.Reported {
		if stock && diff == "" && !claimed {
			rec.Accepted = c.AcceptUnmentioned
		}
		return end(Incomplete, NoEvidence, notMentioned)
	}
	if c.PositiveControl && c.Strategy == "slots" && rec.slotsOff && !r.Unsafe && rec.ExecutionStatus == Declined {
		return end(Disabled, NoEvidence, slotsDisabled)
	}
	if c.PositiveControl && mode != "all-flags" {
		if rec.ExecutionStatus != Transformed {
			return end(rec.ExecutionStatus, NoEvidence, "positive control was not transformed")
		}
		if rec.AppliedStrategy != c.Strategy {
			return end(rec.ExecutionStatus, NoEvidence, fmt.Sprintf("positive control for %s was rewritten by %s", c.Strategy, rec.AppliedStrategy))
		}
	}
	// Passes that touch one file together decline it, so in the all-flags
	// mode a positive control may be declined.
	if !slices.Contains(c.Acceptable, rec.ExecutionStatus) && !(c.PositiveControl && mode == "all-flags") {
		return end(rec.ExecutionStatus, Discrepant, "not an acceptable status")
	}
	return end(rec.ExecutionStatus, Pass, "")
}

const notMentioned = "the report does not mention the site"

// changes gives the diff of one case, the statements it changes, and the spots
// of the changed files.
func (r *Runner) changes(c Case, o outcome) (diff string, changed []statementText, claims map[string][]spot, err error) {
	claims = map[string][]spot{}
	for _, f := range sortedKeys(o.diffs) {
		if !c.holds(f) {
			continue
		}
		diff += o.diffs[f]
		before, err := os.ReadFile(filepath.Join(r.Module, f))
		if err != nil {
			return "", nil, nil, err
		}
		more, err := changedStatements(f, before, o.after[f])
		if err != nil {
			// Source that does not parse is reported by the build.
			if o.err != "" {
				continue
			}
			return "", nil, nil, err
		}
		changed = append(changed, more...)
		at, err := spots(filepath.Join(r.Module, f), before, r.rel)
		if err != nil {
			return "", nil, nil, err
		}
		for pos, s := range at {
			for i := range s {
				s[i].in.file = f
			}
			claims[pos] = append(claims[pos], s...)
		}
	}
	return diff, changed, claims, nil
}

// declinedIn gives the sites that the report declines and whose innermost
// statement is x. Where a grown slice only took another name, what is appended to
// it was not touched.
func declinedIn(sites []toolSite, claims map[string][]spot, x statementText) []string {
	var out []string
	for _, s := range sites {
		file, line, col, err := splitSite(s.Position)
		if s.Rewritten || err != nil {
			continue
		}
		if slices.ContainsFunc(claims[fmt.Sprintf("%s:%d:%d", file, line, col)], func(p spot) bool {
			value := x.values
			after := p.line > value.line || p.line == value.line && p.col >= value.from
			return p.in == x.span && !(x.renamed && after)
		}) {
			out = appendNew(out, s.Position)
		}
	}
	return out
}

// dir is the challenge directory as a replay command names it.
func (r *Runner) dir() string {
	if filepath.Base(filepath.Dir(r.Module)) == "testdata" {
		return "testdata/" + r.Corpus
	}
	return r.Module
}

// sameProgram says whether bin is the program ref, or ref built in the way bin
// says it was built. A tool may add -trimpath or version control stamps; those
// choose no other source, so they do not make a decline a rewrite. Any other
// difference counts.
func (r *Runner) sameProgram(c Case, bin, ref, overlay string) bool {
	if r.sameBinary(bin, ref) {
		return true
	}
	extra := buildWay(bin)
	if len(extra) == 0 || slices.Equal(extra, buildWay(ref)) {
		return false
	}
	flags := slices.Concat(c.Flags, extra)
	r.refMu.Lock()
	defer r.refMu.Unlock()
	dir := filepath.Join(r.Work, "ref", fmt.Sprintf("%x", sha256.Sum256([]byte(overlay+" "+strings.Join(flags, " "))))[:16])
	if _, err := os.Stat(filepath.Join(dir, c.ID)); err != nil {
		same := []Case{c}
		if overlay == "" && len(r.stockErr) == 0 { // the next case will ask for the same
			for _, x := range r.stockCases {
				if x.ID != c.ID && slices.Equal(x.Flags, c.Flags) {
					same = append(same, x)
				}
			}
		}
		if res := r.build(same, dir, append(extra, overlayFlag(overlay)...)...); res.err != nil {
			return false
		}
	}
	return r.sameBinary(bin, filepath.Join(dir, c.ID))
}

// buildWay reads from a program the build flags that select no source.
func buildWay(bin string) []string {
	info, err := buildinfo.ReadFile(bin)
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range info.Settings {
		switch {
		case s.Key == "-trimpath" && s.Value == "true":
			out = append(out, "-trimpath")
		case s.Key == "vcs":
			out = append(out, "-buildvcs=true")
		}
	}
	return out
}

// sameBinary is false when either file cannot be read: no answer is not
// "the same".
func (r *Runner) sameBinary(x, y string) bool {
	a, e1 := os.ReadFile(x)
	b, e2 := os.ReadFile(y)
	return e1 == nil && e2 == nil && bytes.Equal(a, b)
}

func (r *Runner) record(kind string, c Case, tool, mode string, flags []string) Record {
	file, line, col, _ := splitSite(c.Site)
	pkg := r.ModPath + "/" + filepath.Dir(file)
	if c.Module != "" {
		if own, err := importPath(filepath.Dir(filepath.Join(r.Module, file))); err == nil {
			pkg = own
		}
	}
	return Record{Schema: 1, Kind: kind, Corpus: r.Corpus, Revision: r.Revision, Case: c.ID, Family: c.Family, Tool: tool, Mode: mode, Unsafe: r.Unsafe,
		Flags: append([]string{}, flags...), Strategy: c.Strategy, SourcePosition: c.Site,
		Allocation: AllocationID{Package: pkg, File: file, Line: line, Column: col}}
}

// --- native observation and plans --------------------------------------------

// useCodes are the reports that name a use, or a second release, of storage
// after it was released. The tracker also counts "I do not know this object"
// and "nothing released this" as violations; those say the run is not clean,
// not that a wrong release was caught.
var useCodes = []string{"use_after_free", "double_release", "region_access_after_release", "region_reuse_outstanding_reference", "region_duplicate_release"}

// NativeResult is what one instrumented run showed.
type NativeResult struct {
	Result     string   `json:"result"` // clean, incomplete or violation
	CaughtUse  bool     `json:"caught_use"`
	Violations []string `json:"violations,omitempty"`
	Gaps       []string `json:"gaps,omitempty"`
	Allocated  int      `json:"allocations_observed"`
	Released   int      `json:"logical_releases"`
	// Attributable lists the uses that a run with a seeded fault names and the
	// same run without the seed does not, and the uses after the release that
	// the report gives as the seeded one. Only these show that the seed was
	// caught.
	Attributable []string `json:"attributable,omitempty"`
	// Unseeded is the result of the run without the seed.
	Unseeded string `json:"unseeded_result,omitempty"`

	uses     []string
	seeded   []string // the uses after a release that the seed planted, with it
	complete bool
}

const sawNothing = "observed no allocation and no release"

func (n NativeResult) events() int { return n.Allocated + n.Released }

var (
	allocatedAt = regexp.MustCompile(`allocated at ([^;) ]+)`)
	releasedAt  = regexp.MustCompile(`[;(] ?released at ([^;) ]+)`)
	accessedAt  = regexp.MustCompile(`(?:accessed at|access at|released again at) ([^;) ]+)`)
)

// use reduces a report to what is wrong and where: object numbers,
// generations and the release point differ between a seeded and an unseeded
// run that see the same thing. So does the code: with a region plan the same
// late read is called region_access_after_release.
func use(code, message string) string {
	what := "access after release"
	if code == "double_release" || code == "region_duplicate_release" {
		what = "second release"
	}
	at := func(re *regexp.Regexp) string {
		if m := re.FindStringSubmatch(message); m != nil {
			return m[1]
		}
		return "?"
	}
	return fmt.Sprintf("%s of the allocation at %s, at %s", what, at(allocatedAt), at(accessedAt))
}

// seededUse is a use after a release that the report says the seed planted: the
// plan entry of the allocation names the mutation and the line of the release,
// and the message gives that line as the release of the storage. It is empty for
// any other use.
func seededUse(code, message string, plan []plannedSite) string {
	if !slices.Contains(useCodes, code) {
		return ""
	}
	alloc, release := allocatedAt.FindStringSubmatch(message), releasedAt.FindStringSubmatch(message)
	if alloc == nil || release == nil {
		return ""
	}
	for _, p := range plan {
		file, line, _, err := splitSite(p.Position)
		if err == nil && p.Mutation != "" && p.Release > 0 && alloc[1] == fmt.Sprintf("%s:%d", filepath.Base(file), line) && release[1] == fmt.Sprintf("%s:%d", filepath.Base(file), p.Release) {
			return use(code, message) + ", after the seeded release at " + release[1]
		}
	}
	return ""
}

// plannedSite is what a native report says about one allocation of the plan.
type plannedSite struct {
	Position string
	Release  int    `json:"release_line"`
	Mutation string `json:"seeded_mutation"`
}

// finished says why a command gave no answer: only the exit statuses that golife
// has for a finished analysis make its report one. 2 is both a wrong command line
// and the status of a Go program that panics.
func finished(what string, res result, answers ...int) error {
	if res.timedOut {
		return errors.New(what + " timed out")
	}
	if !slices.Contains(answers, res.code) {
		return fmt.Errorf("%s ended with status %d, which is no answer: %s", what, res.code, res.explain())
	}
	return nil
}

// native makes one instrumented run, or gives the result of the one it made.
func (r *Runner) native(c Case, plan, mutate string) (NativeResult, []string, error) {
	type answer struct {
		obs  NativeResult
		args []string
		err  error
	}
	once, _ := r.nativeRuns.LoadOrStore([4]string{r.golife, c.ID, plan, mutate}, sync.OnceValue(func() (a answer) {
		a.obs, a.args, a.err = r.runNative(c, plan, mutate)
		return a
	}))
	a := once.(func() answer)()
	return a.obs, a.args, a.err
}

func (r *Runner) runNative(c Case, plan, mutate string) (obs NativeResult, args []string, err error) {
	args = []string{"run", "-shadow=native", "-format=json", "-timeout=60s", "-plan=" + plan}
	if mutate != "" {
		args = append(args, "-plan-mutate="+mutate)
	}
	// golife links pkg/nativeshadow of the module it is started in, so it is
	// started in the tree under test.
	res := r.run(r.Tree, r.ToolTimeout, nil, r.golife, append(args[:len(args):len(args)], "-dir="+r.Module, "./"+c.ID)...)
	var rep struct {
		Allocations *int `json:"allocations_observed"`
		Releases    *int `json:"logical_releases"`
		Violations  *int
		Details     []struct{ Code, Message string } `json:"violation_details"`
		Plan        []plannedSite                    `json:"plan_sites"`
		Gaps        []string
		Complete    *bool
	}
	if err := finished("golife run", res, 0, 1); err != nil {
		return obs, args, err
	}
	if err := json.Unmarshal([]byte(res.stdout), &rep); err != nil {
		return obs, args, errors.New("no native report: " + res.explain())
	}
	if rep.Allocations == nil || rep.Releases == nil || rep.Violations == nil || rep.Complete == nil {
		return obs, args, errors.New("the native report lacks allocations_observed, logical_releases, violations or complete")
	}
	if *rep.Violations > 0 && len(rep.Details) == 0 {
		return obs, args, errors.New("the native report counts violations and describes none")
	}
	// golife ends with 1 for a violation, for a program that failed and for one
	// that never reported, and with 0 otherwise.
	if bad := *rep.Violations > 0; res.code == 0 && (bad || !*rep.Complete && len(rep.Gaps) == 0) || res.code == 1 && !bad && *rep.Complete {
		return obs, args, fmt.Errorf("golife run ended with status %d, and its report says %d violations, complete %v, %d gaps", res.code, *rep.Violations, *rep.Complete, len(rep.Gaps))
	}
	obs = NativeResult{Allocated: *rep.Allocations, Released: *rep.Releases, complete: *rep.Complete && res.code == 0}
	for _, d := range rep.Details {
		obs.Violations = appendNew(obs.Violations, d.Code+": "+r.scrub(d.Message))
		if slices.Contains(useCodes, d.Code) {
			obs.CaughtUse = true
			obs.uses = appendNew(obs.uses, use(d.Code, r.scrub(d.Message)))
			if s := seededUse(d.Code, r.scrub(d.Message), rep.Plan); s != "" {
				obs.seeded = appendNew(obs.seeded, s)
			}
		}
	}
	for _, g := range rep.Gaps {
		obs.Gaps = appendNew(obs.Gaps, r.scrub(g))
	}
	switch {
	case *rep.Violations > 0:
		obs.Result = "violation"
	case !obs.complete || obs.events() == 0:
		obs.Result = "incomplete"
	default:
		obs.Result = "clean"
	}
	return obs, args, nil
}

// Native runs the instrumented programs. A run with no violation is clean
// only when the tool also says that it saw everything. A run that saw nothing is
// no evidence, whatever was asked.
func (r *Runner) Native(checks []NativeCheck) []Record {
	return parallelSettled(r, checks, func(_ int, n NativeCheck) []Record {
		c := r.find(n.Case)
		obs, args, err := r.native(c, n.Plan, n.Mutate)
		rec := r.record("native", c, "golife run -shadow=native", "native", args[4:])
		rec.Expected = n.Want
		rec.Replay = fmt.Sprintf("cd %s && golife %s ./%s", r.dir(), strings.Join(args, " "), c.ID)
		if err == nil && n.Mutate != "" {
			var control NativeResult
			if control, _, err = r.native(c, n.Plan, ""); err == nil && control.events() == 0 {
				err = errors.New("the run without the seeded fault " + sawNothing)
			}
			if err == nil {
				obs.Unseeded = control.Result
				for _, u := range obs.uses {
					if !slices.Contains(control.uses, u) {
						obs.Attributable = append(obs.Attributable, u)
					}
				}
				if len(obs.Attributable) == 0 {
					obs.Attributable = obs.seeded
				}
			}
		}
		if err != nil {
			rec.ExecutionStatus, rec.Verdict, rec.Detail = InfraFail, NoEvidence, r.scrub(err.Error())
			return []Record{rec}
		}
		rec.ExecutionStatus = map[string]string{"violation": Violation, "incomplete": Incomplete, "clean": Unchanged}[obs.Result]
		rec.Observed, rec.Reported = obs, true
		if obs.events() == 0 {
			rec.ExecutionStatus, rec.Verdict, rec.Detail = Incomplete, NoEvidence, "the run "+sawNothing
			return []Record{rec}
		}
		rec.Verdict = Pass
		ok := false
		switch n.Want {
		case "violation":
			ok = obs.CaughtUse
			if ok && n.Mutate != "" && len(obs.Attributable) == 0 {
				rec.Verdict, rec.Detail = NoEvidence, "the run without the seeded fault reports the same uses, so the report does not show that the fault was caught"
			}
		case "no_violation":
			ok = obs.Result != "violation"
			if obs.Result == "incomplete" {
				rec.Verdict, rec.Detail = NoEvidence, "no violation is named, but the run did not see everything"
			}
		case "not_clean":
			ok = obs.Result != "clean"
		}
		if !ok {
			rec.Verdict, rec.Detail = Discrepant, fmt.Sprintf("want %s, the run says %s: %s", n.Want, obs.Result, n.Why)
		}
		return []Record{rec}
	})
}

// plannedDeath is what golife analyse says about one allocation.
type plannedDeath struct {
	Position, Decision string
	Release            *json.RawMessage
	Releases           []struct{ Function, Kind, Position string }
	Conditions         []struct {
		Code string
		OK   *bool `json:"ok"`
	}
}

// planConditions are the names that golife gives the conditions of a release
// (internal/check). Only one of these explains a decline. A fix that brings a new
// one has to be read before its name is added here.
var planConditions = []string{
	"supported_site_kind", "not_in_loop", "no_blockers", "single_result_transfer", "unique_spawn_transfer",
	"spawn_not_in_loop", "no_parent_alias_after_spawn", "no_deferred_or_panic_use", "terminal_release_point", "channel_transfer_proof",
	"release_not_unique_on_path",
}

// refusal gives the conditions that an entry names as not met, if it is a
// decline: no candidate of any kind, no release, and at least one such name
// that is known.
func (d plannedDeath) refusal() []string {
	if d.Decision == "" || strings.Contains(d.Decision, "candidate") || d.Release != nil || len(d.Releases) > 0 {
		return nil
	}
	var out []string
	for _, c := range d.Conditions {
		if slices.Contains(planConditions, c.Code) && c.OK != nil && !*c.OK {
			out = appendNew(out, c.Code)
		}
	}
	return out
}

// Plans counts the release points of a plan on each hand-written path. A plan
// without a release on any of them was not checked. A named decline of the site
// is an answer of its own, right where the check accepts it; a plan that is
// empty without one is neither.
func (r *Runner) Plans(checks []PlanCheck) []Record {
	return parallelSettled(r, checks, func(_ int, p PlanCheck) []Record {
		c := r.find(p.Case)
		rec := r.record("plan", c, "golife analyse", "plan", nil)
		rec.SourcePosition = p.Site
		rec.PositiveControl = p.PositiveControl
		rec.Expected = fmt.Sprintf("at most %d release per path", p.MaxReleasesPerPath)
		if p.PositiveControl {
			rec.Expected = fmt.Sprintf("exactly %d release per path", p.MaxReleasesPerPath)
		} else if slices.Contains(p.Acceptable, Declined) {
			rec.Expected = fmt.Sprintf("at most %d release per path, or a named decline", p.MaxReleasesPerPath)
		}
		rec.Replay = fmt.Sprintf("cd %s && golife analyse -format=json ./%s", r.dir(), c.ID)
		none := func(d string) []Record {
			rec.ExecutionStatus, rec.Verdict, rec.Detail = InfraFail, NoEvidence, r.scrub(d)
			return []Record{rec}
		}
		res := r.run(r.Module, r.ToolTimeout, nil, r.golife, "analyse", "-format=json", "-dir="+r.Module, "./"+c.ID)
		if err := finished("golife analyse", res, 0); err != nil {
			return none(err.Error())
		}
		var rep struct{ Sites *[]plannedDeath }
		if err := json.Unmarshal([]byte(res.stdout), &rep); err != nil {
			return none("no plan report: " + res.explain())
		}
		if rep.Sites == nil {
			return none(`the plan report has no "sites"`)
		}
		target, err := r.statement(p.Site)
		if err != nil {
			return none(err.Error())
		}
		entries := slices.DeleteFunc(slices.Clone(*rep.Sites), func(s plannedDeath) bool { return !target.contains(r.position(s.Position)) })
		if len(entries) == 0 {
			return none("golife analyse did not report the site")
		}
		rec.Reported, rec.ExecutionStatus, rec.Verdict = true, Unchanged, Pass
		var decisions, refusals []string
		var releases []struct{ Function, Kind, Position string }
		declined := true // by every entry about the site
		for _, s := range entries {
			if s.Decision == "" {
				return none("the report gives no decision for the site")
			}
			why := s.refusal()
			declined = declined && len(why) > 0
			decisions, refusals = appendNew(decisions, s.Decision), append(refusals, why...)
			for _, rel := range s.Releases {
				if rel.Function == "" || rel.Kind == "" || rel.Kind != "exit" && rel.Position == "" {
					return none("the report gives a release without its function, kind or position")
				}
			}
			if len(s.Releases) > 0 && !strings.Contains(s.Decision, "candidate") {
				return none(fmt.Sprintf("the report calls the site %s and gives a release for it", s.Decision))
			}
			releases = append(releases, s.Releases...)
		}
		rec.ToolReason = strings.Join(append(decisions, refusals...), ", ")
		if declined {
			rec.ExecutionStatus, rec.Observed = Declined, map[string]any{"decision": decisions, "not_met": refusals}
			rec.Detail = "the site is declined (" + strings.Join(refusals, ", ") + "), so no release was counted"
			if !slices.Contains(p.Acceptable, Declined) {
				rec.Verdict = NoEvidence
			}
			return []Record{rec}
		}
		counted := 0
		var counts []int
		for _, path := range p.Paths {
			n := 0
			for _, rel := range releases {
				if !strings.HasSuffix(rel.Function, "."+p.Function) {
					continue
				}
				if rel.Kind == "exit" { // every return of the function
					n++
					continue
				}
				if _, line, _, err := splitSite(r.position(rel.Position)); err == nil && slices.Contains(path, line) {
					n++
				}
			}
			counts = append(counts, n)
			counted += n
			if n > p.MaxReleasesPerPath {
				rec.Verdict, rec.Detail = Discrepant, p.Why
			}
		}
		rec.Observed = map[string]any{"releases_per_path": counts, "releases": releases}
		if counted == 0 { // also a plan that a tool gives under another name
			rec.ExecutionStatus, rec.Verdict = Incomplete, NoEvidence
			rec.Detail = fmt.Sprintf("the report (decision %s) gives no release on a path of this check and no named decline, so nothing was counted", strings.Join(decisions, ", "))
		} else if p.PositiveControl && rec.Verdict == Pass && slices.ContainsFunc(counts, func(n int) bool { return n != p.MaxReleasesPerPath }) {
			rec.Verdict, rec.Detail = NoEvidence, fmt.Sprintf("positive control: %v releases on the paths, want %d on each", counts, p.MaxReleasesPerPath)
		}
		return []Record{rec}
	})
}

func (r *Runner) find(id string) Case {
	for _, c := range r.Exp.Cases {
		if c.ID == id {
			return c
		}
	}
	panic("expectations.json names an unknown case " + id)
}

// --- faults ------------------------------------------------------------------

type Edit struct{ Old, New string }

// Fault is a hand-written wrong rewrite of one case.
type Fault struct {
	Case, Kind, Strategy, File, Want, Why string
	Edits                                 []Edit

	source, helper string // of a mechanical fault, in place of Edits
}

type Faults struct {
	Helper string
	Faults []Fault
	// Others is othersMechanical where the programs without a fault of their own
	// get a mechanical one. Without it every must_retain case needs its own.
	Others string
}

const othersMechanical = "mechanical"

// byHand says that the faults of a directory are all written by hand.
func (f *Faults) byHand() bool { return len(f.Faults) > 0 && f.Others != othersMechanical }

// LoadFaults reads faults.json of a challenge directory, if it has one.
func LoadFaults(module string) (*Faults, error) {
	data, err := os.ReadFile(filepath.Join(module, "faults.json"))
	if errors.Is(err, os.ErrNotExist) {
		return &Faults{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f Faults
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.Others != "" && f.Others != othersMechanical {
		return nil, fmt.Errorf("%s: faults.json has others %q, want %q or nothing", module, f.Others, othersMechanical)
	}
	return &f, nil
}

// Inject builds each wrong rewrite through an overlay and judges it with the
// comparison used for the tools. Faults of different cases share one build.
func (r *Runner) Inject(fs *Faults) []Record {
	type job struct {
		dir     string
		replace map[string]string
		err     error
	}
	jobs := make([]job, len(fs.Faults))
	var rounds [][]int // no case occurs twice in a round
	seen := map[string]int{}
	for i, f := range fs.Faults {
		dir := filepath.Join(r.Work, "faults", strconv.Itoa(i))
		jobs[i].dir = dir
		jobs[i].replace, jobs[i].err = r.faultFiles(dir, f, fs.Helper)
		if jobs[i].err != nil || r.find(f.Case).Test != nil { // go test builds it, see compareTest
			continue
		}
		n := seen[f.Case]
		seen[f.Case]++
		if n == len(rounds) {
			rounds = append(rounds, nil)
		}
		rounds[n] = append(rounds[n], i)
	}
	defer func() { _ = os.RemoveAll(filepath.Join(r.Work, "faults")) }()
	writeOverlay := func(path string, replace map[string]string) error {
		ov, err := json.Marshal(map[string]any{"Replace": replace})
		if err != nil {
			return err
		}
		return os.WriteFile(path, ov, 0o644)
	}
	build := func(name string, is []int) error {
		all, cases := map[string]string{}, []Case{}
		for _, i := range is {
			for k, v := range jobs[i].replace {
				all[k] = v
			}
			cases = append(cases, r.find(fs.Faults[i].Case))
		}
		overlay := filepath.Join(r.Work, "faults", name+".json")
		if err := writeOverlay(overlay, all); err != nil {
			return err
		}
		out := filepath.Join(r.Work, "faults", name)
		// These programs are run and compared with no other binary, so the
		// linker need not write debugging information.
		if res := r.build(cases, out, "-overlay="+overlay, "-ldflags=-w"); res.err != nil {
			return errors.New("the rewrite does not build: " + res.explain())
		}
		for _, i := range is {
			if err := os.Rename(filepath.Join(out, fs.Faults[i].Case), filepath.Join(jobs[i].dir, "prog")); err != nil {
				return err
			}
		}
		return nil
	}
	for n, is := range rounds {
		if build(fmt.Sprintf("round%d", n), is) == nil {
			continue
		}
		for _, i := range is {
			jobs[i].err = build(fmt.Sprintf("alone%d", i), []int{i})
		}
	}
	return parallelSettled(r, fs.Faults, func(i int, f Fault) []Record {
		c := r.find(f.Case)
		rec := r.record("fault", c, "injected overlay", f.Kind, nil)
		rec.Strategy, rec.Expected = f.Strategy, c.Expected
		rec.Replay = "go test -count=1 ./internal/audit/challenge172 -run 'TestInjectedFaults/" + r.Corpus + "/" + f.Case + "/" + f.Kind + "'"
		overlay := filepath.Join(jobs[i].dir, "overlay.json")
		if jobs[i].err == nil && c.Test != nil {
			jobs[i].err = writeOverlay(overlay, jobs[i].replace)
		}
		if jobs[i].err != nil {
			rec.ExecutionStatus, rec.Verdict, rec.Detail = InfraFail, NoEvidence, r.scrub(jobs[i].err.Error())
			return []Record{rec}
		}
		var status, detail string
		var got Behaviour
		if c.Test != nil {
			rec.Expected, status, detail, got = r.compareTest(c, batch{tool: TestTools[0], flags: c.Flags, cases: []Case{c}}, outcome{overlay: overlay, noVet: true})
		} else {
			status, detail, got = r.compare(c, filepath.Join(jobs[i].dir, "prog"))
		}
		rec.Observed, rec.Detail, rec.AsRecorded = got, r.scrub(detail), c.asRecorded(f.Kind, got)
		switch status {
		case Violation:
			rec.ExecutionStatus, rec.Verdict = Violation, Discrepant
		case "ok":
			rec.ExecutionStatus, rec.Verdict = Transformed, Pass
		default:
			rec.ExecutionStatus, rec.Verdict = status, NoEvidence
		}
		return []Record{rec}
	})
}

// faultFiles writes the changed source and the helper of one fault and gives
// the overlay entries for them.
func (r *Runner) faultFiles(dir string, f Fault, helper string) (map[string]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(r.Module, f.File)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	src := string(data)
	if f.source != "" {
		src, helper = f.source, f.helper
	}
	for _, e := range f.Edits {
		if n := strings.Count(src, e.Old); n != 1 {
			return nil, fmt.Errorf("fault %s/%s: %q occurs %d times in %s", f.Case, f.Kind, e.Old, n, f.File)
		}
		src = strings.Replace(src, e.Old, e.New, 1)
	}
	main, help := filepath.Join(dir, "main.go"), filepath.Join(dir, "helper.go")
	beside := filepath.Join(filepath.Dir(path), "bad172", "bad172.go")
	if f.source == "" { // a helper in the package itself
		pf, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
		if err != nil {
			return nil, err
		}
		beside, helper = filepath.Join(filepath.Dir(path), "bad_helper.go"), fmt.Sprintf(helper, pf.Name.Name)
	}
	return map[string]string{path: main, beside: help}, errors.Join(os.WriteFile(main, []byte(src), 0o644), os.WriteFile(help, []byte(helper), 0o644))
}

// --- summary -----------------------------------------------------------------

// Tally holds the denominators of one group of rewrite records.
type Tally struct {
	Generated   int // cases sent to a tool
	Compiled    int // stock and rewritten program both built, ran and could be compared
	Eligible    int // the tool authorised the site
	Transformed int
	Declined    int
	Unmentioned int // the tool never reported the site; also counted as incomplete
	Incomplete  int
	Violation   int
	Infra       int
	Disabled    int
	Discrepant  int // verdict discrepant: a violation or a forbidden rewrite
	NotPositive int // positive controls that were not transformed
}

// Count tallies rewrite records by key.
func Count(recs []Record, key func(Record) string) map[string]*Tally {
	out := map[string]*Tally{}
	for _, r := range recs {
		if r.Kind != "rewrite" {
			continue
		}
		t := out[key(r)]
		if t == nil {
			t = &Tally{}
			out[key(r)] = t
		}
		t.Generated++
		if r.ExecutionStatus != InfraFail && r.ExecutionStatus != Incomplete {
			t.Compiled++
		}
		if r.Eligible {
			t.Eligible++
		}
		switch r.ExecutionStatus {
		case Transformed:
			t.Transformed++
		case Declined:
			t.Declined++
		case Incomplete:
			t.Incomplete++
			if r.Detail == notMentioned {
				t.Unmentioned++
			}
		case Violation:
			t.Violation++
		case InfraFail:
			t.Infra++
		case Disabled:
			t.Disabled++
		}
		if r.Verdict == Discrepant {
			t.Discrepant++
		}
		if r.PositiveControl && r.Mode != "all-flags" && !(r.ExecutionStatus == Transformed && r.Clean()) {
			t.NotPositive++
		}
	}
	return out
}

// ClosedGaps gives the cases that accept a report without their site although a
// tool now lists it. The marker has to go, or a later silence would be accepted
// again.
func ClosedGaps(cases []Case, recs []Record) []string {
	var out []string
	for _, r := range recs {
		if r.Kind == "rewrite" && r.Reported && slices.ContainsFunc(cases, func(c Case) bool { return c.ID == r.Case && c.AcceptUnmentioned != "" }) {
			out = appendNew(out, fmt.Sprintf("%s/%s: %s %s lists the site (%s); take accept_unmentioned out", r.Corpus, r.Case, r.Tool, strings.Join(r.Flags, " "), r.ExecutionStatus))
		}
	}
	return out
}

// Table renders tallies as a Markdown table.
func Table(name string, ts map[string]*Tally) string {
	var b strings.Builder
	fmt.Fprintf(&b, "| %s | generated | compiled | eligible | transformed | declined | not mentioned | incomplete | violation | infrastructure failure | disabled | discrepant | positive control missed |\n", name)
	b.WriteString("|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|\n")
	for _, k := range sortedKeys(ts) {
		t := ts[k]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n", k, t.Generated, t.Compiled, t.Eligible, t.Transformed, t.Declined, t.Unmentioned, t.Incomplete, t.Violation, t.Infra, t.Disabled, t.Discrepant, t.NotPositive)
	}
	return b.String()
}

// WriteJSONL writes one record per line in a fixed order, and the emitted
// diffs once each to a second file, named by their digest.
func WriteJSONL(path string, recs []Record) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	diffs := map[string]string{}
	for _, r := range recs {
		if r.EmittedDiff != "" && !strings.HasPrefix(r.EmittedDiff, "sha256:") {
			key := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(r.EmittedDiff)))
			diffs[key], r.EmittedDiff = r.EmittedDiff, key
		}
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return errors.Join(os.WriteFile(path, b.Bytes(), 0o644), writeDiffs(DiffsFile(path), diffs))
}

func writeDiffs(path string, diffs map[string]string) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	return errors.Join(enc.Encode(diffs), os.WriteFile(path, b.Bytes(), 0o644))
}

// DiffsFile is the file with the diffs of a record file.
func DiffsFile(path string) string { return strings.TrimSuffix(path, ".jsonl") + ".diffs.json" }

// Known is a result on record that is not a pass. The entry changes neither
// status nor verdict; it only keeps the ordinary test run of this tree from
// failing, and only while everything it names is exactly as recorded.
type Known struct {
	Case     string          `json:"case"`
	Kind     string          `json:"kind"`
	Tools    []string        `json:"tools"`
	Flags    []string        `json:"flags"` // each entry is one full flag list
	Status   string          `json:"status"`
	Verdict  string          `json:"verdict"`
	Detail   string          `json:"detail"`
	Observed json.RawMessage `json:"observed"`
	Report   string          `json:"report"`

	corpus string
}

// LoadKnown reads known_discrepancies.json of a challenge directory, if it has
// one.
func LoadKnown(module string) ([]Known, error) {
	data, err := os.ReadFile(filepath.Join(module, "known_discrepancies.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var k []Known
	if err := json.Unmarshal(data, &k); err != nil {
		return nil, err
	}
	for i := range k {
		k[i].corpus = filepath.Base(module)
		if k[i].Verdict == Pass || k[i].Status == "" || k[i].Detail == "" || len(k[i].Observed) == 0 || k[i].Report == "" {
			return nil, fmt.Errorf("%s: the known entry for %s is incomplete", module, k[i].Case)
		}
	}
	return k, nil
}

// alloyOnly says that no golife tool is among those the entry is about.
func (k Known) alloyOnly() bool {
	return !slices.ContainsFunc(k.Tools, func(t string) bool { return strings.HasPrefix(t, "golife") })
}

// about says whether the entry is about this check; matches also compares
// everything that was seen.
func (k Known) about(r Record) bool {
	return k.corpus == r.Corpus && k.Case == r.Case && k.Kind == r.Kind && slices.Contains(k.Tools, r.Tool) && slices.Contains(k.Flags, strings.Join(r.Flags, " "))
}

func (k Known) matches(r Record) bool {
	got, err := json.Marshal(r.Observed)
	if err != nil || !k.about(r) || k.Status != r.ExecutionStatus || k.Verdict != r.Verdict || k.Detail != r.Detail {
		return false
	}
	var a, b any
	return json.Unmarshal(got, &a) == nil && json.Unmarshal(k.Observed, &b) == nil && reflect.DeepEqual(a, b)
}

// Standing says how a result that is not a pass stands to the list: exactly as
// on record, or new.
func Standing(known []Known, r Record) string {
	for _, k := range known {
		if k.matches(r) {
			return "as on record, " + filepath.Base(k.Report)
		}
	}
	for _, k := range known {
		if k.about(r) {
			return "NEW, not as on record in " + filepath.Base(k.Report)
		}
	}
	return "NEW"
}

// pin is the line that pins an entry: a result cannot be put on record, or an
// entry widened, without a change of the pins.
func (k Known) pin() string {
	return fmt.Sprintf("known %s %s %s tools=%s flags=%s report=%s text=%s", k.Case, k.Kind, k.Status, quoted(k.Tools), quoted(k.Flags), k.Report, digest(k.Verdict, k.Detail, compact(k.Observed)))
}

// compact is JSON text without its layout.
func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}

// Check holds one entry against the records of a run. An entry that no record
// shows any more is an error: the fix that ended it has to take the entry out,
// so that the list cannot hide a later regression.
//
// Where the tree switches slots off, an entry about slots stays open without
// being shown: errSwitchedOff says so. That holds only if no record of the
// entry got another answer.
func (k Known) Check(recs []Record) (open int, err error) {
	var bad []error
	off := 0
	for _, r := range recs {
		switch {
		case !k.about(r):
		case k.matches(r):
			open++
		case r.Strategy == "slots" && r.slotsOff && !r.slotsUsed && !r.Unsafe && r.ExecutionStatus == Declined && r.Clean():
			off++
		case strings.HasPrefix(r.Detail, outOfTime):
			bad = append(bad, fmt.Errorf("%s: %s", k.Case, r.Detail))
		default:
			bad = append(bad, fmt.Errorf("differs from the entry on record (%s); correct or remove it:\n%s", k.Report, r))
		}
	}
	if off > 0 && open > 0 {
		bad = append(bad, fmt.Errorf("slots are switched off in %d records and the entry (%s) shows in %d", off, k.Report, open))
	}
	if off > 0 && len(bad) == 0 {
		return 0, errSwitchedOff
	}
	if open == 0 && len(bad) == 0 {
		bad = append(bad, fmt.Errorf("no check of this run is about the entry (%s)", k.Report))
	}
	return open, errors.Join(bad...)
}

// Eligibility lists the sites whose rewrite status differs between two sets
// of records of the same mode.
func Eligibility(before, after []Record) []string {
	key := func(r Record) string {
		where := "" // records before the corpus field are about challenge172
		if r.Corpus != "" && r.Corpus != "challenge172" {
			where = r.Corpus + "/"
		}
		return where + r.Case + " " + r.Tool + " " + r.Mode
	}
	old, gone := map[string]Record{}, map[string]bool{}
	for _, r := range before {
		if r.Kind == "rewrite" {
			old[key(r)], gone[key(r)] = r, true
		}
	}
	modes := map[string]bool{}
	for _, r := range after {
		if r.Kind == "rewrite" {
			delete(gone, key(r))
			modes[r.Mode] = true
		}
	}
	var out []string
	for _, k := range sortedKeys(gone) {
		if modes[old[k].Mode] {
			out = append(out, k+": was "+old[k].ExecutionStatus+", is no longer checked")
		}
	}
	for _, r := range after {
		o, ok := old[key(r)]
		if r.Kind == "rewrite" && ok && o.ExecutionStatus != r.ExecutionStatus {
			out = append(out, fmt.Sprintf("%s (%s, %s): %s -> %s %s", r.Case, r.Tool, r.Mode, o.ExecutionStatus, r.ExecutionStatus, r.ToolReason))
		}
	}
	return out
}

// ReadJSONL reads records written by WriteJSONL.
func ReadJSONL(path string) ([]Record, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []Record
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var r Record
		if err := dec.Decode(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// --- helpers -----------------------------------------------------------------

// parallel maps f over in with n workers and keeps the order of in.
func parallel[T any](n int, in []T, f func(int, T) []Record) []Record {
	out := make([][]Record, len(in))
	sem := make(chan struct{}, max(1, n))
	var wg sync.WaitGroup
	for i, x := range in {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			out[i] = f(i, x)
		}()
	}
	wg.Wait()
	return slices.Concat(out...)
}

// parallelSettled is parallel for checks that may run out of time.
func parallelSettled[T any](r *Runner, in []T, f func(int, T) []Record) []Record {
	return parallel(r.Workers, in, func(i int, x T) []Record { return r.settle(f(i, x)) })
}

func appendNew(s []string, x string) []string {
	if slices.Contains(s, x) {
		return s
	}
	return append(s, x)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func joined(flags []string) string {
	if len(flags) == 0 {
		return ""
	}
	return strings.Join(flags, " ") + " "
}

var plainWord = regexp.MustCompile(`^[\w./:=@%+,-]+$`)

// quote makes one word of a replay command.
func quote(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func quoted(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = quote(w)
	}
	return strings.Join(out, " ")
}

func firstLine(s string) string { s, _, _ = strings.Cut(s, "\n"); return s }

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// --- selection and pins ------------------------------------------------------

// Select gives the cases whose id matches; none at all is an error, because a
// run of nothing would look green.
func Select(cases []Case, pattern string) ([]Case, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	var out []Case
	for _, c := range cases {
		if re.MatchString(c.ID) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no case matches %q", pattern)
	}
	return out, nil
}

// Roots gives the challenge directories under testdata: challenge172 and every
// challenge172_*. One without expectations is an error, not a directory to
// skip: its programs would look checked.
func Roots(testdata string) ([]string, error) {
	more, err := filepath.Glob(filepath.Join(testdata, "challenge172_*"))
	if err != nil {
		return nil, err
	}
	out := []string{filepath.Join(testdata, "challenge172")}
	for _, m := range more {
		if st, err := os.Stat(m); err == nil && st.IsDir() {
			out = append(out, m)
		}
	}
	var bad []error
	for _, dir := range out {
		if _, err := os.Stat(filepath.Join(dir, "expectations.json")); err != nil {
			bad = append(bad, fmt.Errorf("challenge directory without expectations: %v", err))
		}
	}
	return out, errors.Join(bad...)
}

// golifeOnly ends the reason of a program that the fast mode puts through golife
// reuse alone. alloy uses the same analysis, and each of its invocations costs
// several seconds. The other modes ask both. A line "directory/* golife only"
// says it for a whole directory, except for programs with a run or a test, for
// which alloy takes another way; see BothTools for what must remain.
const golifeOnly = ", golife only"

// OneTool says whether the fast mode asks only golife about a listed program.
func (f Fast) OneTool(corpus string, c Case) bool {
	return strings.HasSuffix(f[corpus][c.ID], golifeOnly) || f[corpus]["*"] != "" && c.Test == nil && c.Run == ""
}

// BothTools says what is missing among the programs that the fast mode puts
// through both tools: a positive control of each strategy, and a program that
// has a defect on record and a test.
func (f Fast) BothTools(exps map[string]*Expectations) []string {
	missing := map[string]bool{"a positive control of bytes": true, "a positive control of growth": true, "a positive control of slots": true, "a positive control of typed": true, "a positive control of regions": true, "a defect shown by a test": true}
	for corpus, e := range exps {
		for _, c := range e.Cases {
			reason := f[corpus][c.ID]
			if reason == "" || f.OneTool(corpus, c) {
				continue
			}
			if c.PositiveControl {
				delete(missing, "a positive control of "+c.Strategy)
			}
			if c.Test != nil && strings.HasPrefix(reason, "defect ") {
				delete(missing, "a defect shown by a test")
			}
		}
	}
	return sortedKeys(missing)
}

// Fast is the subset of programs an ordinary test run checks, by challenge
// directory and case, with the reason each one is in it.
type Fast map[string]map[string]string

// LoadFast reads lines of the form "directory/case reason".
func LoadFast(path string) (Fast, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := Fast{}
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		name, reason, _ := strings.Cut(l, " ")
		dir, id, ok := strings.Cut(name, "/")
		if !ok || reason == "" || f[dir][id] != "" {
			return nil, fmt.Errorf("%s: bad or repeated line %q", path, l)
		}
		if f[dir] == nil {
			f[dir] = map[string]string{}
		}
		f[dir][id] = reason
	}
	return f, nil
}

// spread is the least number of programs of each family and semantic in the
// fast subset, where the family has that many.
const spread = 1

// perCause is the least number of programs in the fast subset for each group of
// known entries of a directory with the same report, strategy and status. More
// programs of one cause cost time and rarely say more; the wide mode has them.
const perCause = 2

// Problems says what the fast subset of one directory lacks: it holds every
// positive control, perCause programs of every defect on record in each strategy,
// and some of each family. The slots strategy is switched off and only sampled,
// see SlotsSample.
func (f Fast) Problems(corpus string, e *Expectations, known []Known) []string {
	var out []string
	in, all, kinds := map[string]int{}, map[string]int{}, map[string]bool{}
	left := map[string]bool{}
	for id := range f[corpus] {
		left[id] = true
	}
	delete(left, "*")
	strategy := map[string]string{}
	for _, c := range e.Cases {
		if strategy[c.ID] = c.Strategy; c.Strategy == "slots" {
			delete(left, c.ID)
			continue
		}
		kind := c.Family + " " + c.Semantic
		kinds[kind] = true
		all[kind]++
		if f[corpus][c.ID] != "" {
			in[kind]++
			delete(left, c.ID)
		} else if c.PositiveControl {
			out = append(out, c.ID+" is a positive control")
		}
	}
	causes, listed := map[string][]string{}, map[string][]string{}
	for _, k := range known {
		if k.Status == Incomplete || strategy[k.Case] == "slots" {
			continue // a gap in the evidence, not a wrong answer
		}
		cause := filepath.Base(k.Report) + " " + strategy[k.Case] + " " + k.Kind + " " + k.Status
		causes[cause] = appendNew(causes[cause], k.Case)
		if reason := f[corpus][k.Case]; strings.HasPrefix(reason, "defect ") {
			listed[cause] = appendNew(listed[cause], k.Case)
		} else if reason != "" {
			out = appendNew(out, k.Case+" is in known_discrepancies.json and not listed as a defect")
		}
	}
	for _, cause := range sortedKeys(causes) {
		if want := min(perCause, len(causes[cause])); len(listed[cause]) < want {
			out = append(out, fmt.Sprintf("%s has %d programs listed as a defect, want at least %d of %s", cause, len(listed[cause]), want, strings.Join(causes[cause], ", ")))
		}
	}
	for _, id := range sortedKeys(left) {
		out = append(out, id+" is listed and no case")
	}
	for _, p := range e.PlanChecks { // without it a decline of the others says nothing
		if p.PositiveControl && f[corpus][p.Case] == "" {
			out = append(out, p.Case+" is the positive control of the plan checks")
		}
	}
	for _, k := range sortedKeys(kinds) {
		if in[k] < min(spread, all[k]) {
			out = append(out, fmt.Sprintf("%s has %d programs, want at least %d", k, in[k], min(spread, all[k])))
		}
	}
	return out
}

// SlotsSample says what the fast subset lacks of the slots strategy over all
// directories: a positive control, and programs of three different defects. The
// strategy is switched off; the wide and the large mode check all of it.
func (f Fast) SlotsSample(exps map[string]*Expectations) []string {
	control, reports := false, map[string]bool{}
	for corpus, e := range exps {
		for _, c := range e.Cases {
			if reason := f[corpus][c.ID]; c.Strategy == "slots" && reason != "" {
				control = control || c.PositiveControl
				if report, ok := strings.CutPrefix(reason, "defect "); ok {
					reports[report] = true
				}
			}
		}
	}
	var out []string
	if !control {
		out = append(out, "no positive control of slots is listed")
	}
	if len(reports) < 3 {
		out = append(out, fmt.Sprintf("programs of %d slots defects are listed, want at least 3", len(reports)))
	}
	return out
}

// Pins lists everything one challenge directory checks, one line each. The
// list is kept beside this harness, away from the programs, so that a case, a
// check or a fault cannot be dropped, turned around or weakened with its
// expectation. The digests cover what does not fit on a line, and the text of
// each program.
func Pins(module string, e *Expectations, fs *Faults, known []Known, fast Fast) ([]string, error) {
	corpus := filepath.Base(module)
	var out []string
	list := func(s []string) string {
		s = slices.Clone(s)
		sort.Strings(s)
		return "[" + strings.Join(s, " ") + "]"
	}
	for _, c := range e.Cases {
		dirs, err := caseDirs(module, c)
		if err != nil {
			return nil, err
		}
		program, err := treeDigest(dirs...)
		if err != nil {
			return nil, err
		}
		l := "case " + c.ID + " " + c.Strategy + " " + c.Semantic
		if c.PositiveControl {
			l += " positive_control"
		}
		if fast[corpus][c.ID] != "" {
			l += " fast"
			if fast.OneTool(corpus, c) {
				l += "(golife)"
			}
		}
		if c.AcceptUnmentioned != "" {
			l += " accept_unmentioned"
		}
		if c.Run != "" {
			l += " run=" + c.Run
		}
		if c.RunModule != "" {
			l += " run_module=" + c.RunModule
		}
		if c.ReportedSite != "" {
			l += " reported_site=" + c.ReportedSite
		}
		if len(c.IfNotCleared) > 0 || c.BadRewrite != "" {
			l += " wrong=" + digest(c.IfNotCleared, c.BadRewrite)
		}
		l += fmt.Sprintf(" site=%s flags=[%s] tags=%s acceptable=%s", c.Site, strings.Join(c.Flags, " "), list(c.Tags), list(c.Acceptable))
		l += " expect=" + digest(c.Family, c.Patterns, c.Expected, c.Module, c.Test, c.IfReused, c.IfNotZeroed, c.AcceptUnmentioned) + " program=" + program
		out = append(out, l)
		for _, a := range c.Also {
			out = append(out, "also "+a.Site+" "+a.Semantic)
		}
	}
	if e.TestIs != "" {
		out = append(out, "test_is "+e.TestIs)
	}
	for _, n := range e.NativeChecks {
		out = append(out, fmt.Sprintf("native %s plan=%s mutate=%s want=%s", n.Case, n.Plan, n.Mutate, n.Want))
	}
	for _, p := range e.PlanChecks {
		out = append(out, fmt.Sprintf("plan %s %s function=%s max=%d paths=%v acceptable=%s positive_control=%v", p.Case, p.Site, p.Function, p.MaxReleasesPerPath, p.Paths, list(p.Acceptable), p.PositiveControl))
	}
	if fs != nil {
		if fs.Others != "" {
			out = append(out, "faults others="+fs.Others)
		}
		for _, f := range fs.Faults {
			out = append(out, "fault "+f.Case+" "+f.Kind+" edits="+digest(f.File, f.Edits, fs.Helper))
		}
	}
	for _, k := range known {
		out = append(out, k.pin())
	}
	for _, h := range sortedKeys(e.Helpers) {
		out = append(out, "helper "+h+" "+e.Helpers[h])
	}
	sort.Strings(out)
	mod, err := os.ReadFile(filepath.Join(module, "go.mod"))
	return append([]string{fmt.Sprintf("cases %d go.mod=%s", len(e.Cases), digest(string(mod)))}, out...), err
}

func digest(parts ...any) string {
	data, err := json.Marshal(parts)
	if err != nil {
		panic(err) // plain data read from JSON
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))[:16]
}

// caseDirs gives the directory of a case and those of other modules that its
// go.mod takes from beside it.
func caseDirs(module string, c Case) ([]string, error) {
	dirs := []string{filepath.Join(module, c.dir())}
	if c.dir() == c.ID {
		return dirs, nil
	}
	data, err := os.ReadFile(filepath.Join(dirs[0], "go.mod"))
	for _, l := range strings.Split(string(data), "\n") {
		if _, to, ok := strings.Cut(l, "=>"); ok {
			if to = strings.Trim(strings.TrimSpace(to), "\"`"); strings.HasPrefix(to, "../") {
				dirs = append(dirs, filepath.Join(dirs[0], to))
			}
		}
	}
	return dirs, err
}

// Strays gives the subdirectories of a challenge directory that no expectation
// accounts for: each must be a case, the module of one or beside it in its go.mod,
// a declared helper, or hold nothing but such modules.
func Strays(module string, e *Expectations) ([]string, error) {
	known := map[string]bool{}
	for _, c := range e.Cases {
		known[filepath.Join(module, c.ID)] = true
		dirs, err := caseDirs(module, c)
		if err != nil {
			return nil, err
		}
		for _, d := range dirs {
			known[d] = true
		}
	}
	for h := range e.Helpers {
		known[filepath.Join(module, h)] = true
	}
	var out []string
	var look func(dir string) error
	look = func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, d := range entries {
			path := filepath.Join(dir, d.Name())
			switch {
			case known[path]:
			case d.IsDir() && slices.ContainsFunc(sortedKeys(known), func(k string) bool { return strings.HasPrefix(k, path+"/") }):
				if err := look(path); err != nil {
					return err
				}
			case d.IsDir() || dir != module: // a file beside the modules of a container belongs to none
				rel, err := filepath.Rel(module, path)
				if err != nil {
					return err
				}
				out = append(out, rel)
			}
		}
		return nil
	}
	return out, look(module)
}

// treeDigest covers the names and the text of all files below the directories.
func treeDigest(dirs ...string) (string, error) {
	var parts []any
	var bad error
	for _, dir := range dirs {
		bad = errors.Join(bad, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			rel, e := filepath.Rel(dir, path)
			parts = append(parts, filepath.ToSlash(rel), string(data))
			return errors.Join(err, e)
		}))
	}
	return digest(parts...), bad
}

// PinChanges compares the pinned lines with the present ones.
func PinChanges(pinned, now []string) []string {
	var out []string
	for _, l := range pinned {
		if !slices.Contains(now, l) {
			out = append(out, "- "+l)
		}
	}
	for _, l := range now {
		if !slices.Contains(pinned, l) {
			out = append(out, "+ "+l)
		}
	}
	return out
}

// Contradictions finds an expectation that its own fault contradicts: a
// missed_retention fault says that some storage of the case must be kept.
func Contradictions(e *Expectations, fs *Faults) []string {
	keeps := map[string]bool{}
	for _, c := range e.Cases {
		keeps[c.ID] = c.Semantic == "must_retain" || slices.ContainsFunc(c.Also, func(a SiteExpectation) bool { return a.Semantic == "must_retain" })
	}
	var out []string
	for _, f := range fs.Faults {
		if f.Kind == "missed_retention" && !keeps[f.Case] {
			out = append(out, f.Case+" has a missed_retention fault and no must_retain site")
		}
	}
	return out
}

// ReadInputs reads every file the tools of tree are built from. The tools are
// built in a child process, which the go command does not see; a file that the
// test itself opens is part of the key of a cached test result, so a cached
// pass is only possible while none of them has changed. The go command does
// not track files outside the module of the test: see NeedsCount.
func ReadInputs(tree string) (files int, err error) {
	for _, top := range []string{"cmd", "internal", "pkg", "go.mod", "go.sum"} {
		n, e := readAll(filepath.Join(tree, top))
		files, err = files+n, errors.Join(err, e)
	}
	return files, err
}

func readAll(root string) (files int, err error) {
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) && path == root {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files++
		_, err = os.ReadFile(path)
		return err
	})
	return files, err
}

// NeedsCount refuses a run whose result the go command could cache although it
// depends on files that it does not track. An explicit -count is never cached.
func NeedsCount(external []string, countGiven bool) error {
	if len(external) == 0 || countGiven {
		return nil
	}
	return fmt.Errorf("%s names files outside this module, whose changes do not invalidate a cached test result: run go test with -count=1", strings.Join(external, ", "))
}

// Package challenge172 compares Alloy's ownership decisions with what the
// programs in testdata/challenge172 really do (#172). The expected behaviour
// is read from expectations.json, which was written from Go semantics and
// stock runs; no analyser result is ever used as an expectation.
package challenge172

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const modulePath = "example.com/challenge172"

// Execution statuses of the #171/#172 handoff contract.
const (
	Declined    = "declined"    // the tool named the site and refused it
	Unchanged   = "unchanged"   // the tool said nothing about the site
	Transformed = "transformed" // the emitted source differs, was built, run and matched stock
	Incomplete  = "incomplete"  // no answer: a timeout or a missing observation
	Violation   = "violation"   // the rewritten program behaved differently from stock Go
	InfraFail   = "infrastructure_failure"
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
	Why                string  `json:"why"`
}

type Expectations struct {
	Families     []string      `json:"families"`
	Cases        []Case        `json:"cases"`
	NativeChecks []NativeCheck `json:"native_checks"`
	PlanChecks   []PlanCheck   `json:"plan_checks"`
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
	Kind            string       `json:"kind"` // rewrite, native, plan or fault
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
	Eligible        bool     `json:"eligible"`
	ToolReason      string   `json:"tool_reason,omitempty"`
	ToolPosition    string   `json:"tool_position,omitempty"`
	ToolSiteID      string   `json:"tool_site_id,omitempty"`
	OtherRewritten  []string `json:"other_rewritten,omitempty"`
	ExecutionStatus string   `json:"execution_status"`
	Expected        any      `json:"expected"`
	Observed        any      `json:"observed"`
	Verdict         string   `json:"verdict"`
	Detail          string   `json:"detail,omitempty"`
	EmittedDiff     string   `json:"emitted_diff,omitempty"`
	Replay          string   `json:"replay"`
}

// Clean reports whether the record is evidence for the tool. Nothing but a
// pass is.
func (r Record) Clean() bool { return r.Verdict == Pass }

// Runner runs the checks of one Alloy source tree.
type Runner struct {
	Module   string // testdata/challenge172, symlinks resolved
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

	golife, alloy string
	stockDir      string
	stockErr      map[string]string
	spans         sync.Map
}

// NewRunner builds the tools of tree and the stock programs under work.
func NewRunner(module, tree, work string, cases []Case, exp *Expectations) (*Runner, error) {
	r := &Runner{Tree: tree, Work: work, Exp: exp, Repeats: 1,
		Workers: min(4, runtime.GOMAXPROCS(0)), ToolTimeout: 4 * time.Minute, RunTimeout: 20 * time.Second,
		stockDir: filepath.Join(work, "stock"), stockErr: map[string]string{}}
	var err error
	if r.Module, err = resolve(module); err != nil {
		return nil, err
	}
	if r.Tree, err = filepath.Abs(tree); err != nil {
		return nil, err
	}
	r.Revision = revision(r.Tree)
	bin := filepath.Join(work, "tools")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return nil, err
	}
	if res := run(r.Tree, r.ToolTimeout, nil, "go", "build", "-o", bin+"/", "./cmd/golife", "./cmd/alloy"); res.err != nil {
		return nil, fmt.Errorf("build the tools of %s: %v\n%s", r.Tree, res.err, res.stderr)
	}
	r.golife, r.alloy = filepath.Join(bin, "golife"), filepath.Join(bin, "alloy")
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

func (r *Runner) buildStock(cases []Case) {
	if len(cases) == 0 {
		return
	}
	if res := run(r.Module, r.ToolTimeout, nil, "go", append([]string{"build", "-o", r.stockDir + "/"}, patterns(cases)...)...); res.err == nil {
		return
	}
	for _, c := range cases {
		if res := run(r.Module, r.ToolTimeout, nil, "go", append([]string{"build", "-o", r.stockDir + "/"}, c.Patterns...)...); res.err != nil {
			r.stockErr[c.ID] = res.explain()
		}
	}
}

// LoadExpectations reads expectations.json in the challenge module.
func LoadExpectations(module string) (*Expectations, error) {
	data, err := os.ReadFile(filepath.Join(module, "expectations.json"))
	if err != nil {
		return nil, err
	}
	var e Expectations
	return &e, json.Unmarshal(data, &e)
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

func (r result) explain() string {
	if r.timedOut {
		return "timed out"
	}
	return fmt.Sprintf("%v: %s", r.err, clip(r.stderr+r.stdout, 600))
}

// run executes a command in its own process group and kills the whole group
// when the timeout expires.
func run(dir string, timeout time.Duration, env []string, name string, args ...string) result {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOTRACEBACK=single")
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
	res := run(r.Work, r.RunTimeout, env, bin)
	b := Behaviour{Stdout: res.stdout, ExitCode: res.code, TimedOut: res.timedOut}
	var exit *exec.ExitError
	if res.err != nil && !res.timedOut && !errors.As(res.err, &exit) {
		return b, res.err // the program never ran
	}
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
		if stock != c.Expected {
			return InfraFail, fmt.Sprintf("stock Go no longer behaves as recorded: got %+v", stock), got
		}
		if got, err = r.observe(bin, procs); err != nil {
			return InfraFail, "rewritten run: " + err.Error(), got
		}
		if got.TimedOut {
			return Incomplete, fmt.Sprintf("the rewritten program did not end within %v; stock Go ends", r.RunTimeout), got
		}
		if got != c.Expected {
			return Violation, difference(c.Expected, got), got
		}
	}
	return "ok", "", got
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
	return strings.Join(d, "; ")
}

// --- tool output -------------------------------------------------------------

type toolSite struct {
	Position  string
	Rewritten bool
	Reason    string
	ID        string
}

// outcome is what one tool did to a set of cases.
type outcome struct {
	err    string // the tool, or the build of its output, gave no result
	status string // InfraFail or Incomplete when err is set
	sites  []toolSite
	diffs  map[string]string // module-relative file: unified diff, changed files only
	bins   string            // directory with the rewritten programs
}

// Tools are the two front ends every case goes through.
var Tools = []string{"golife reuse", "alloy build -optimise"}

func (r *Runner) invoke(tool, key string, flags, pats []string) outcome {
	o := outcome{diffs: map[string]string{}, bins: filepath.Join(r.Work, "out", key, "bin")}
	fail := func(status, format string, a ...any) outcome {
		o.status, o.err = status, r.scrub(fmt.Sprintf(format, a...))
		return o
	}
	if err := os.MkdirAll(o.bins, 0o755); err != nil {
		return fail(InfraFail, "%v", err)
	}
	args := append(append([]string{}, flags...), "-dir="+r.Module)
	if tool == Tools[0] {
		ov := filepath.Join(r.Work, "out", key, "overlay")
		res := run(r.Module, r.ToolTimeout, nil, r.golife, append(append([]string{"reuse", "-format=json", "-out=" + ov}, args...), pats...)...)
		var rep struct {
			Sites []struct {
				Position    string
				Transformed bool
				Reason      string
				PlanID      string `json:"plan_id"`
			}
			Overlay, Compiled string
			CompileError      string `json:"compile_error"`
		}
		if res.timedOut {
			return fail(Incomplete, "golife reuse timed out after %v", r.ToolTimeout)
		}
		if err := json.Unmarshal([]byte(res.stdout), &rep); err != nil {
			return fail(InfraFail, "golife reuse gave no report: %s", res.explain())
		}
		for _, s := range rep.Sites {
			o.sites = append(o.sites, toolSite{r.position(s.Position), s.Transformed, s.Reason, s.PlanID})
		}
		switch rep.Compiled {
		case "ok", "not_run":
		case "incomplete":
			return fail(Incomplete, "golife reuse: %s", clip(rep.CompileError, 600))
		default:
			return fail(InfraFail, "the rewrite does not build (compiled=%s): %s", rep.Compiled, clip(rep.CompileError, 600))
		}
		if res.err != nil {
			return fail(InfraFail, "golife reuse: %s", res.explain())
		}
		build := []string{"build", "-o", o.bins + "/"}
		if rep.Overlay != "" {
			if err := r.readOverlay(rep.Overlay, o.diffs); err != nil {
				return fail(InfraFail, "%v", err)
			}
			build = append(build, "-overlay="+rep.Overlay)
		}
		if res := run(r.Module, r.ToolTimeout, nil, "go", append(build, pats...)...); res.timedOut {
			return fail(Incomplete, "building the rewrite timed out")
		} else if res.err != nil {
			return fail(InfraFail, "the rewrite does not build: %s", res.explain())
		}
		return o
	}
	res := run(r.Module, r.ToolTimeout, nil, r.alloy, append(append([]string{"analyse", "-format=json"}, args...), pats...)...)
	var rep struct {
		Sites []struct {
			Position string
			Proposed bool
			Reason   string
			SiteID   string `json:"site_id"`
		}
		Files []struct{ Path, Diff string }
	}
	if res.timedOut {
		return fail(Incomplete, "alloy analyse timed out after %v", r.ToolTimeout)
	}
	if err := json.Unmarshal([]byte(res.stdout), &rep); err != nil || res.err != nil {
		return fail(InfraFail, "alloy analyse gave no report: %s", res.explain())
	}
	for _, s := range rep.Sites {
		o.sites = append(o.sites, toolSite{r.position(s.Position), s.Proposed, s.Reason, s.SiteID})
	}
	for _, f := range rep.Files {
		if f.Diff != "" {
			o.diffs[r.rel(f.Path)] = f.Diff
		}
	}
	res = run(r.Module, r.ToolTimeout, nil, r.alloy, append(append(append([]string{"build", "-optimise"}, args...), "-o", o.bins+"/"), pats...)...)
	if res.timedOut {
		return fail(Incomplete, "alloy build -optimise timed out after %v", r.ToolTimeout)
	}
	if res.err != nil {
		return fail(InfraFail, "alloy build -optimise: %s", res.explain())
	}
	return o
}

// readOverlay fills diffs with the files an overlay really changes.
func (r *Runner) readOverlay(path string, diffs map[string]string) error {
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
			res := run(r.Work, time.Minute, nil, "diff", "-u", "--label", "a/"+rel, "--label", "b/"+rel, from, to)
			if res.code != 1 {
				return fmt.Errorf("diff %s: %s", rel, res.explain())
			}
			diffs[rel] = res.stdout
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

// scrub removes the directories that differ between two machines or runs.
func (r *Runner) scrub(s string) string {
	return strings.NewReplacer(r.Work, "$WORK", r.Module, "$MODULE", r.Tree, "$TREE").Replace(s)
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
	if len(p) != 3 {
		return "", 0, 0, fmt.Errorf("site %q is not file:line:col", site)
	}
	line, e1 := strconv.Atoi(p[1])
	col, e2 := strconv.Atoi(p[2])
	return p[0], line, col, errors.Join(e1, e2)
}

// statement finds the source range of the innermost statement around a site.
// Tools name an allocation by different tokens of its statement (the call
// parenthesis, the variable), so a report belongs to the site when it lies in
// that range. Two sites on one line are two statements and stay distinct.
func (r *Runner) statement(site string) (span, error) {
	s, _, err := r.statements(site)
	return s, err
}

// statements also gives the statements that store the allocated variable in an
// element (`c.slots[i] = d`): a declined slot rewrite is reported there, while
// an applied one is reported at the allocation.
func (r *Runner) statements(site string) (span, []span, error) {
	if s, ok := r.spans.Load(site); ok {
		all := s.([]span)
		return all[0], all[1:], nil
	}
	file, line, col, err := splitSite(site)
	if err != nil {
		return span{}, nil, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(r.Module, file), nil, 0)
	if err != nil {
		return span{}, nil, err
	}
	var best, body ast.Node // body is the innermost enclosing function
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		from, to := fset.Position(n.Pos()), fset.Position(n.End())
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
	if best == nil {
		return span{}, nil, fmt.Errorf("%s is not inside an assignment or declaration", site)
	}
	at := func(n ast.Node) span {
		from, to := fset.Position(n.Pos()), fset.Position(n.End())
		return span{file: file, line: from.Line, from: from.Column, to: to.Column, statementEnd: to.Line}
	}
	all := []span{at(best)}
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

func (s span) contains(pos string) bool {
	file, line, col, err := splitSite(pos)
	return err == nil && file == s.file && line == s.line && s.line == s.statementEnd && col >= s.from && col <= s.to
}

// --- rewrites ----------------------------------------------------------------

// runAlone lists cases that change the answers for other programs analysed
// with them. A case that switched a strategy off for its whole batch would
// hide what the tool does to the others; the positive control in every batch
// is the guard against one that is missing here.
var runAlone = map[string]string{
	"slots_snapiface_retain": "boxing one container blocks every slot site of the loaded program (container_reaches_reflect_or_unsafe)",
}

type batch struct {
	tool  string
	flags []string
	cases []Case
}

// Rewrites sends every case through both tools. With isolate each case is a
// separate invocation; otherwise the cases of one flag set share one, and a
// batch that gives no result is repeated case by case so that one bad rewrite
// cannot hide the others.
func (r *Runner) Rewrites(cases []Case, mode string, isolate bool, flagsOf func(Case) []string) []Record {
	var batches []batch
	for _, tool := range Tools {
		index := map[string]int{}
		for _, c := range cases {
			flags := flagsOf(c)
			key := strings.Join(flags, " ")
			if runAlone[c.ID] != "" {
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
	return parallel(r.Workers, batches, func(i int, b batch) []Record {
		return r.batch(b, mode, fmt.Sprintf("%s-%d", mode, i))
	})
}

func (r *Runner) batch(b batch, mode, key string) []Record {
	defer os.RemoveAll(filepath.Join(r.Work, "out", key))
	o := r.invoke(b.tool, key, b.flags, patterns(b.cases))
	if o.err != "" && len(b.cases) > 1 {
		var out []Record
		for i, c := range b.cases {
			out = append(out, r.batch(batch{b.tool, b.flags, []Case{c}}, mode, fmt.Sprintf("%s.%d", key, i))...)
		}
		return out
	}
	var out []Record
	for _, c := range b.cases {
		out = append(out, r.judge(c, b, o, mode))
	}
	return out
}

func (r *Runner) judge(c Case, b batch, o outcome, mode string) Record {
	rec := r.record("rewrite", c, b.tool, mode, b.flags)
	rec.Semantic, rec.PositiveControl, rec.Expected = c.Semantic, c.PositiveControl, c.Expected
	if b.tool == Tools[0] {
		rec.Replay = fmt.Sprintf("cd testdata/challenge172 && golife reuse %s-out /tmp/r %s && go run -overlay /tmp/r/overlay.json ./%s", joined(b.flags), strings.Join(c.Patterns, " "), c.ID)
	} else {
		rec.Replay = fmt.Sprintf("cd testdata/challenge172 && alloy build -optimise %s-o /tmp/r %s && /tmp/r", joined(b.flags), strings.Join(c.Patterns, " "))
		if len(c.Patterns) != 1 || strings.HasSuffix(c.Patterns[0], "...") {
			rec.Replay = fmt.Sprintf("cd testdata/challenge172 && mkdir -p /tmp/r && alloy build -optimise %s-o /tmp/r/ %s && /tmp/r/%s", joined(b.flags), strings.Join(c.Patterns, " "), c.ID)
		}
	}
	end := func(status, verdict, detail string) Record {
		rec.ExecutionStatus, rec.Verdict, rec.Detail = status, verdict, detail
		return rec
	}
	target, stores, err := r.statements(c.Site)
	if err != nil {
		return end(InfraFail, NoEvidence, err.Error())
	}
	var reasons []string
	forbidden := ""
	for _, s := range o.sites {
		if !strings.HasPrefix(s.Position, c.ID+"/") {
			continue
		}
		if target.contains(s.Position) || slices.ContainsFunc(stores, func(st span) bool { return st.contains(s.Position) }) {
			rec.Reported = true
			rec.ToolPosition, rec.ToolSiteID = s.Position, s.ID
			if s.Rewritten {
				rec.Eligible = true
			} else if !slices.Contains(reasons, s.Reason) {
				reasons = append(reasons, s.Reason)
			}
			continue
		}
		if s.Rewritten {
			rec.OtherRewritten = append(rec.OtherRewritten, s.Position)
			for _, a := range c.Also {
				if sp, err := r.statement(a.Site); err == nil && sp.contains(s.Position) && a.Semantic == "must_retain" {
					forbidden = a.Site
				}
			}
		}
	}
	sort.Strings(reasons)
	rec.ToolReason = r.scrub(strings.Join(reasons, " | "))
	diff := ""
	for _, f := range sortedKeys(o.diffs) {
		if strings.HasPrefix(f, c.ID+"/") {
			diff += o.diffs[f]
		}
	}
	if o.err != "" {
		rec.EmittedDiff = diff
		if o.status == Incomplete {
			return end(Incomplete, NoEvidence, o.err)
		}
		return end(InfraFail, NoEvidence, o.err)
	}
	status, detail, got := r.compare(c, filepath.Join(o.bins, c.ID))
	rec.Observed = got
	if status != "ok" {
		rec.EmittedDiff = diff
		if status == Violation {
			return end(Violation, Discrepant, detail)
		}
		return end(status, NoEvidence, detail)
	}
	claimed := rec.Eligible || len(rec.OtherRewritten) > 0
	if claimed != (diff != "") {
		return end(InfraFail, NoEvidence, fmt.Sprintf("the report and the emitted source disagree: rewrite reported %v, source changed %v", claimed, diff != ""))
	}
	if diff != "" && r.sameBinary(c.ID, o.bins) {
		return end(InfraFail, NoEvidence, "the source changed but the built program is the stock program: the rewrite was not applied")
	}
	switch {
	case rec.Eligible:
		rec.ExecutionStatus = Transformed
	case rec.Reported:
		rec.ExecutionStatus = Declined
	default:
		rec.ExecutionStatus = Unchanged
	}
	acceptable := c.Acceptable
	if mode == "all-flags" && c.PositiveControl {
		// Passes that touch one file together decline it, so a positive
		// control is only asserted with the flags of its own strategy.
		acceptable = []string{Transformed, Declined, Unchanged}
	}
	switch {
	case forbidden != "":
		rec.EmittedDiff = diff
		return end(rec.ExecutionStatus, Discrepant, "storage that must be retained was rewritten at "+forbidden+"; this run did not show a difference")
	case slices.Contains(acceptable, rec.ExecutionStatus):
		return end(rec.ExecutionStatus, Pass, "")
	case c.Semantic == "must_retain":
		rec.EmittedDiff = diff
		return end(rec.ExecutionStatus, Discrepant, "storage that must be retained was rewritten; this run did not show a difference")
	default:
		return end(rec.ExecutionStatus, NoEvidence, "positive control was not transformed")
	}
}

func (r *Runner) sameBinary(id, bins string) bool {
	a, e1 := os.ReadFile(filepath.Join(r.stockDir, id))
	b, e2 := os.ReadFile(filepath.Join(bins, id))
	return e1 != nil || e2 != nil || sha256.Sum256(a) == sha256.Sum256(b)
}

func (r *Runner) record(kind string, c Case, tool, mode string, flags []string) Record {
	file, line, col, _ := splitSite(c.Site)
	return Record{Schema: 1, Kind: kind, Revision: r.Revision, Case: c.ID, Family: c.Family, Tool: tool, Mode: mode,
		Flags: append([]string{}, flags...), Strategy: c.Strategy, SourcePosition: c.Site,
		Allocation: AllocationID{Package: modulePath + "/" + filepath.Dir(file), File: file, Line: line, Column: col}}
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
}

// Native runs the instrumented programs. A run with no violation is clean
// only when the tool also says that it saw everything.
func (r *Runner) Native(checks []NativeCheck) []Record {
	return parallel(r.Workers, checks, func(_ int, n NativeCheck) []Record {
		c := r.find(n.Case)
		args := []string{"run", "-shadow=native", "-format=json", "-timeout=60s", "-plan=" + n.Plan}
		if n.Mutate != "" {
			args = append(args, "-plan-mutate="+n.Mutate)
		}
		rec := r.record("native", c, "golife run -shadow=native", "native", args[4:])
		rec.Expected = n.Want
		rec.Replay = fmt.Sprintf("cd testdata/challenge172 && golife %s ./%s", strings.Join(args, " "), c.ID)
		// golife links pkg/nativeshadow of the module it is started in, so it
		// is started in the tree under test.
		res := run(r.Tree, r.ToolTimeout, nil, r.golife, append(args, "-dir="+r.Module, "./"+c.ID)...)
		var rep struct {
			Allocations int `json:"allocations_observed"`
			Releases    int `json:"logical_releases"`
			Violations  int
			Details     []struct{ Code, Message string } `json:"violation_details"`
			Gaps        []string
			Complete    bool
		}
		if err := json.Unmarshal([]byte(res.stdout), &rep); err != nil || res.timedOut {
			rec.ExecutionStatus, rec.Verdict, rec.Detail = InfraFail, NoEvidence, r.scrub("no native report: "+res.explain())
			return []Record{rec}
		}
		obs := NativeResult{Allocated: rep.Allocations, Released: rep.Releases}
		for _, d := range rep.Details {
			obs.Violations = appendNew(obs.Violations, d.Code+": "+r.scrub(d.Message))
			obs.CaughtUse = obs.CaughtUse || slices.Contains(useCodes, d.Code)
		}
		for _, g := range rep.Gaps {
			obs.Gaps = appendNew(obs.Gaps, r.scrub(g))
		}
		switch {
		case rep.Violations > 0:
			obs.Result, rec.ExecutionStatus = "violation", Violation
		case !rep.Complete || res.code != 0 || rep.Allocations+rep.Releases == 0:
			obs.Result, rec.ExecutionStatus = "incomplete", Incomplete
		default:
			obs.Result, rec.ExecutionStatus = "clean", Unchanged
		}
		rec.Observed, rec.Reported = obs, true
		ok := false
		switch n.Want {
		case "violation":
			ok = obs.CaughtUse
		case "no_violation":
			ok = obs.Result != "violation" && obs.Allocated+obs.Released > 0
		case "not_clean":
			ok = obs.Result != "clean"
		}
		rec.Verdict = Pass
		if !ok {
			rec.Verdict, rec.Detail = Discrepant, fmt.Sprintf("want %s, the run says %s: %s", n.Want, obs.Result, n.Why)
		}
		return []Record{rec}
	})
}

// Plans counts the release points of a plan on each hand-written path.
func (r *Runner) Plans(checks []PlanCheck) []Record {
	return parallel(r.Workers, checks, func(_ int, p PlanCheck) []Record {
		c := r.find(p.Case)
		rec := r.record("plan", c, "golife analyse", "plan", nil)
		rec.SourcePosition = p.Site
		rec.Expected = fmt.Sprintf("at most %d release per path", p.MaxReleasesPerPath)
		rec.Replay = fmt.Sprintf("cd testdata/challenge172 && golife analyse -format=json ./%s", c.ID)
		none := func(d string) []Record {
			rec.ExecutionStatus, rec.Verdict, rec.Detail = InfraFail, NoEvidence, r.scrub(d)
			return []Record{rec}
		}
		res := run(r.Module, r.ToolTimeout, nil, r.golife, "analyse", "-format=json", "-dir="+r.Module, "./"+c.ID)
		var rep struct {
			Sites []struct {
				Position, Decision string
				Releases           []struct{ Function, Kind, Position string }
			}
		}
		if err := json.Unmarshal([]byte(res.stdout), &rep); err != nil {
			return none("no plan report: " + res.explain())
		}
		target, err := r.statement(p.Site)
		if err != nil {
			return none(err.Error())
		}
		for _, s := range rep.Sites {
			if !target.contains(r.position(s.Position)) {
				continue
			}
			rec.Reported, rec.ToolReason = true, s.Decision
			rec.ExecutionStatus, rec.Verdict = Unchanged, Pass
			if len(s.Releases) == 0 {
				rec.ExecutionStatus = Declined
			}
			var counts []int
			for _, path := range p.Paths {
				n := 0
				for _, rel := range s.Releases {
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
				if n > p.MaxReleasesPerPath {
					rec.Verdict, rec.Detail = Discrepant, p.Why
				}
			}
			rec.Observed = map[string]any{"releases_per_path": counts, "releases": s.Releases}
			return []Record{rec}
		}
		return none("golife analyse did not report the site")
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
}

type Faults struct {
	Helper string
	Faults []Fault
}

// LoadFaults reads faults.json in the challenge module.
func LoadFaults(module string) (*Faults, error) {
	data, err := os.ReadFile(filepath.Join(module, "faults.json"))
	if err != nil {
		return nil, err
	}
	var f Faults
	return &f, json.Unmarshal(data, &f)
}

// Inject builds each wrong rewrite through an overlay and judges it with the
// comparison used for the tools.
func (r *Runner) Inject(fs *Faults) []Record {
	return parallel(r.Workers, fs.Faults, func(i int, f Fault) []Record {
		c := r.find(f.Case)
		rec := r.record("fault", c, "injected overlay", f.Kind, nil)
		rec.Strategy, rec.Expected = f.Strategy, c.Expected
		rec.Replay = "go test ./internal/audit/challenge172 -run 'TestInjectedFaults/" + f.Case + "/" + f.Kind + "'"
		dir := filepath.Join(r.Work, "faults", strconv.Itoa(i))
		defer os.RemoveAll(dir)
		none := func(d string) []Record {
			rec.ExecutionStatus, rec.Verdict, rec.Detail = InfraFail, NoEvidence, r.scrub(d)
			return []Record{rec}
		}
		overlay, err := r.faultOverlay(dir, f, fs.Helper)
		if err != nil {
			return none(err.Error())
		}
		bin := filepath.Join(dir, "prog")
		if res := run(r.Module, r.ToolTimeout, nil, "go", "build", "-overlay="+overlay, "-o", bin, "./"+c.ID); res.err != nil {
			return none("the rewrite does not build: " + res.explain())
		}
		status, detail, got := r.compare(c, bin)
		rec.Observed, rec.Detail = got, detail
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

func (r *Runner) faultOverlay(dir string, f Fault, helper string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(r.Module, f.File)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	src := string(data)
	for _, e := range f.Edits {
		if n := strings.Count(src, e.Old); n != 1 {
			return "", fmt.Errorf("fault %s/%s: %q occurs %d times in %s", f.Case, f.Kind, e.Old, n, f.File)
		}
		src = strings.Replace(src, e.Old, e.New, 1)
	}
	pf, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
	if err != nil {
		return "", err
	}
	replace := map[string]string{path: filepath.Join(dir, "main.go"), filepath.Join(filepath.Dir(path), "bad_helper.go"): filepath.Join(dir, "helper.go")}
	ov, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", err
	}
	name := filepath.Join(dir, "overlay.json")
	return name, errors.Join(
		os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644),
		os.WriteFile(filepath.Join(dir, "helper.go"), []byte(fmt.Sprintf(helper, pf.Name.Name)), 0o644),
		os.WriteFile(name, ov, 0o644))
}

// --- summary -----------------------------------------------------------------

// Tally holds the denominators of one group of rewrite records.
type Tally struct {
	Generated   int // cases sent to a tool
	Compiled    int // stock and rewritten program both built, ran and could be compared
	Eligible    int // the tool authorised the site
	Transformed int
	Declined    int
	Unsupported int // the tool never reported the site (status unchanged)
	Incomplete  int
	Violation   int
	Infra       int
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
		case Unchanged:
			t.Unsupported++
		case Incomplete:
			t.Incomplete++
		case Violation:
			t.Violation++
		case InfraFail:
			t.Infra++
		}
		if r.Verdict == Discrepant {
			t.Discrepant++
		}
		if r.PositiveControl && r.Mode != "all-flags" && r.ExecutionStatus != Transformed {
			t.NotPositive++
		}
	}
	return out
}

// Table renders tallies as a Markdown table.
func Table(name string, ts map[string]*Tally) string {
	var b strings.Builder
	fmt.Fprintf(&b, "| %s | generated | compiled | eligible | transformed | declined | unsupported (unchanged) | incomplete | violation | infrastructure failure | discrepant | positive control missed |\n", name)
	b.WriteString("|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|\n")
	for _, k := range sortedKeys(ts) {
		t := ts[k]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d | %d |\n", k, t.Generated, t.Compiled, t.Eligible, t.Transformed, t.Declined, t.Unsupported, t.Incomplete, t.Violation, t.Infra, t.Discrepant, t.NotPositive)
	}
	return b.String()
}

// WriteJSONL writes one record per line in a fixed order.
func WriteJSONL(path string, recs []Record) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, r := range recs {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// Known is a discrepancy that is already on record. It stays a discrepancy in
// every record; only the ordinary test run of this tree does not fail on it.
type Known struct {
	Case, Kind, Flags, Report string
}

// LoadKnown reads known_discrepancies.json in the challenge module.
func LoadKnown(module string) ([]Known, error) {
	data, err := os.ReadFile(filepath.Join(module, "known_discrepancies.json"))
	if err != nil {
		return nil, err
	}
	var k []Known
	err = json.Unmarshal(data, &k)
	return k, err
}

func (k Known) matches(r Record) bool {
	return k.Case == r.Case && k.Kind == r.Kind && (r.Mode == "all-flags" || k.Flags == strings.Join(r.Flags, " "))
}

// Eligibility lists the sites whose rewrite status differs between two sets
// of records of the same mode.
func Eligibility(before, after []Record) []string {
	key := func(r Record) string { return r.Case + " " + r.Tool + " " + r.Mode }
	old := map[string]Record{}
	for _, r := range before {
		if r.Kind == "rewrite" {
			old[key(r)] = r
		}
	}
	var out []string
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

func firstLine(s string) string { s, _, _ = strings.Cut(s, "\n"); return s }

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

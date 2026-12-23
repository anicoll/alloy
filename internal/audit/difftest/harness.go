package difftest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Site is the subset of golife's JSON site report the harness uses.
type Site struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Function     string `json:"function"`
	Object       string `json:"object"`
	Position     string `json:"position"`
	Decision     string `json:"decision"`
	Strategy     string `json:"strategy"`
	Verification string `json:"verification"`
	Release      *Rel   `json:"release"`
	Releases     []Rel  `json:"releases"`
	Reasons      []struct {
		Code string `json:"code"`
	} `json:"reasons"`
}

// Rel is one proposed release point.
type Rel struct {
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Position string `json:"position"`
}

type report struct {
	Sites      []Site `json:"sites"`
	ModelCheck struct {
		Sound      bool              `json:"sound"`
		Complete   bool              `json:"complete"`
		Violations []json.RawMessage `json:"violations"`
	} `json:"model_check"`
}

// Result is the outcome of checking one program.
type Result struct {
	Seed               int64
	Profile            string
	CompileOK          bool
	StockOut           string
	Sites              int
	Candidates         int
	NonSliceCandidates int // candidate sites the oracle cannot poison
	Releases           int // proposed release points on candidates
	Poisoned           int // release points the harness could poison
	Unpoisonable       int
	Mismatch           bool // poisoned execution differs from stock: analyser decision unsafe
	Detail             string
	PoisonedOut        string
	Decisions          []Site
	Plan               string // poison plan, human readable
	Err                string
}

// BuildTimeout bounds each `go build` the harness starts.
const BuildTimeout = 5 * time.Minute

// toolEnv goes to golife and to `go build`, never to a generated program. Most
// of a comparison's CPU time is golife loading the standard library, and 40% of
// that was the garbage collector. A process ends after a few hundred megabytes,
// so it need not collect; the limit is for one that would not end.
// The setting changes when memory is freed, not what the tools print.
var toolEnv = []string{"GOGC=off", "GOMEMLIMIT=2GiB"}

// Harness runs programs against a golife binary.
type Harness struct {
	Golife  string
	Timeout time.Duration
	Reps    int
	// AllowExit accepts a non-zero exit of the stock program as part of its
	// behaviour (quiet programs end in panic(checksum)).
	AllowExit bool
	// SameFuncOnly poisons only releases located in the allocating function.
	// A release in a callee shared by several sites would otherwise poison
	// the buffers of sites the analyser declined (a false positive of the oracle).
	SameFuncOnly bool
}

func run(ctx context.Context, dir string, env []string, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	// Own process group, killed as a whole on expiry, so no descendant
	// outlives the deadline or holds the output pipes open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	return so.String(), se.String(), err
}

// WriteProgram writes src to dir as a standalone module.
func WriteProgram(dir, src string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module gen\n\ngo 1.27\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644)
}

func (h *Harness) buildRun(ctx context.Context, dir, src, tag string) (string, error) {
	pd := filepath.Join(dir, tag)
	if err := WriteProgram(pd, src); err != nil {
		return "", err
	}
	bin := filepath.Join(pd, "prog")
	bctx, bcancel := context.WithTimeout(ctx, BuildTimeout)
	_, se, err := run(bctx, pd, toolEnv, "go", "build", "-o", bin, ".")
	bcancel()
	if err != nil {
		return "", fmt.Errorf("build: %v: %s", err, firstLines(se, 4))
	}
	var outs []string
	for i := 0; i < h.Reps; i++ {
		rctx, cancel := context.WithTimeout(ctx, h.Timeout)
		so, se, err := run(rctx, pd, nil, bin)
		timedOut := rctx.Err() != nil
		cancel()
		// Positive rule: a run counts only if the program ran to the end by
		// itself (exit status 0, or a non-zero exit it chose). A timeout or
		// any kill is an error, never a comparable output.
		var ee *exec.ExitError
		if timedOut {
			return "", fmt.Errorf("run %d timed out after %v and was killed; no output is comparable", i, h.Timeout)
		}
		if err != nil && !(errors.As(err, &ee) && ee.Exited()) {
			return "", fmt.Errorf("run %d did not run to completion: %v", i, err)
		}
		o := so
		if err != nil {
			o += "EXIT:" + err.Error() + " " + firstLines(se, 3)
		}
		outs = append(outs, o)
	}
	// Report the first output that differs from the first run, else the first.
	for _, o := range outs[1:] {
		if o != outs[0] {
			return "NONDET:" + outs[0] + "|" + o, nil
		}
	}
	return outs[0], nil
}

func firstLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	if len(l) > n {
		l = l[:n]
	}
	return strings.Join(l, " / ")
}

// Analyse runs golife analyse -format=json on the program in dir.
func (h *Harness) Analyse(ctx context.Context, dir string) ([]Site, error) {
	sites, _, err := h.AnalyseFull(ctx, dir)
	return sites, err
}

// AnalyseFull also returns the model checker's violation count.
func (h *Harness) AnalyseFull(ctx context.Context, dir string) ([]Site, int, error) {
	so, se, err := run(ctx, dir, toolEnv, h.Golife, "analyse", "-format=json", "-dir", dir, ".")
	if err != nil {
		return nil, 0, fmt.Errorf("golife analyse: %v: %s", err, firstLines(se, 4))
	}
	var r report
	if err := json.Unmarshal([]byte(so), &r); err != nil {
		return nil, 0, err
	}
	return r.Sites, len(r.ModelCheck.Violations), nil
}

// Check generates the oracle verdict for src.
func (h *Harness) Check(ctx context.Context, work, src string) *Result {
	res := &Result{}
	base := filepath.Join(work, "orig")
	if err := WriteProgram(base, src); err != nil {
		res.Err = err.Error()
		return res
	}
	stock, err := h.buildRun(ctx, work, src, "orig")
	if err != nil {
		res.Err = "stock: " + err.Error()
		return res
	}
	res.CompileOK = true
	res.StockOut = stock
	if strings.HasPrefix(stock, "NONDET:") || (!h.AllowExit && strings.Contains(stock, "EXIT:")) {
		res.Err = "stock program nondeterministic or failing: " + stock
		return res
	}
	sites, err := h.Analyse(ctx, base)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	res.Sites = len(sites)
	res.Decisions = sites
	var rels []Rel
	for _, s := range sites {
		if s.Decision != "candidate" {
			continue
		}
		res.Candidates++
		if !byteStore(s) {
			// The oracle poisons []byte backing stores only; a released
			// struct or other object cannot be poisoned through its slice.
			res.NonSliceCandidates++
			continue
		}
		for _, r := range s.Releases {
			if h.SameFuncOnly && r.Function != s.Function {
				continue
			}
			rels = append(rels, r)
		}
		if len(s.Releases) == 0 && s.Release != nil && !(h.SameFuncOnly && s.Release.Function != s.Function) {
			rels = append(rels, *s.Release)
		}
	}
	res.Releases = len(rels)
	if len(rels) == 0 {
		return res
	}
	psrc, plan, npoison, err := Poison(src, filepath.Join(base, "main.go"), rels)
	if err != nil {
		res.Err = "poison: " + err.Error()
		return res
	}
	res.Poisoned = npoison
	res.Unpoisonable = len(rels) - npoison
	res.Plan = plan
	if npoison == 0 {
		return res
	}
	pout, err := h.buildRun(ctx, work, psrc, "poison")
	if err != nil {
		res.Err = "poisoned build: " + err.Error()
		return res
	}
	res.PoisonedOut = pout
	if pout != stock {
		res.Mismatch = true
		res.Detail = fmt.Sprintf("stock=%q poisoned=%q", stock, pout)
	}
	return res
}

var posRe = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)$`)

// Poison rewrites src: after the statement containing each release
// position, the released backing store is overwritten with 0xEE. It
// returns the new source, a plan description and the number of release
// points poisoned.
func Poison(src, path string, rels []Rel) (string, string, int, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.go", src, parser.ParseComments)
	if err != nil {
		return "", "", 0, err
	}
	type ins struct {
		after ast.Stmt
		expr  string
	}
	var plan []ins
	var desc []string
	seen := map[string]bool{}
	for _, r := range rels {
		m := posRe.FindStringSubmatch(r.Position)
		if m == nil || filepath.Base(m[1]) != "main.go" {
			continue
		}
		line, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		if seen[m[2]+":"+m[3]] {
			continue
		}
		seen[m[2]+":"+m[3]] = true
		target := lineColToPos(fset, f, line, col)
		if !target.IsValid() {
			continue
		}
		var base ast.Expr
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.IndexExpr:
				if x.Lbrack == target {
					base = x.X
				}
			case *ast.SliceExpr:
				if x.Lbrack == target {
					base = x.X
				}
			}
			return true
		})
		if base == nil {
			continue
		}
		stmt := enclosingListStmt(f, target)
		if stmt == nil {
			continue
		}
		if _, isRet := stmt.(*ast.ReturnStmt); isRet {
			continue
		}
		var eb bytes.Buffer
		printer.Fprint(&eb, token.NewFileSet(), base)
		plan = append(plan, ins{after: stmt, expr: eb.String()})
		desc = append(desc, fmt.Sprintf("%s:%d:%d poison %s after stmt@line %d", filepath.Base(m[1]), line, col, eb.String(), fset.Position(stmt.Pos()).Line))
	}
	if len(plan) == 0 {
		return src, "", 0, nil
	}
	// Textual insertion after the end offset of each statement, last first.
	type edit struct {
		off  int
		text string
	}
	var edits []edit
	for _, p := range plan {
		end := fset.Position(p.after.End()).Offset
		txt := fmt.Sprintf("\n\t_poisonBytes(%s)\n", p.expr)
		edits = append(edits, edit{end, txt})
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].off > edits[j].off })
	out := src
	for _, e := range edits {
		out = out[:e.off] + e.text + out[e.off:]
	}
	out = strings.Replace(out, "package main\n", "package main\n\nimport _unsafe \"unsafe\"\n", 1)
	out += "\nfunc _poisonBytes[T any](p []T) {\n\tvar z T\n\tn := cap(p) * int(_unsafe.Sizeof(z))\n\tif n == 0 {\n\t\treturn\n\t}\n\tb := _unsafe.Slice((*byte)(_unsafe.Pointer(_unsafe.SliceData(p[:cap(p)]))), n)\n\tfor i := range b {\n\t\tb[i] = 0xEE\n\t}\n}\n"
	return out, strings.Join(desc, "; "), len(plan), nil
}

func lineColToPos(fset *token.FileSet, f *ast.File, line, col int) token.Pos {
	tf := fset.File(f.Pos())
	if tf == nil || line < 1 || line > tf.LineCount() {
		return token.NoPos
	}
	return tf.LineStart(line) + token.Pos(col-1)
}

// enclosingListStmt returns the innermost statement that sits directly in
// a statement list (block / case clause) and contains pos.
func enclosingListStmt(f *ast.File, pos token.Pos) ast.Stmt {
	var best ast.Stmt
	ast.Inspect(f, func(n ast.Node) bool {
		var list []ast.Stmt
		switch x := n.(type) {
		case *ast.BlockStmt:
			list = x.List
		case *ast.CaseClause:
			list = x.Body
		case *ast.CommClause:
			list = x.Body
		default:
			return true
		}
		for _, s := range list {
			if s.Pos() <= pos && pos < s.End() {
				best = s
			}
		}
		return true
	})
	return best
}

var byteArrayRe = regexp.MustCompile(`\(\*\[[0-9]+\]u?int8\)|\(\*\[[0-9]+\]byte\)`)

// byteStore reports whether the site is a []byte backing store, the only
// object the oracle can poison.
func byteStore(s Site) bool {
	return s.Object == "slice backing store" || byteArrayRe.MatchString(s.Object)
}

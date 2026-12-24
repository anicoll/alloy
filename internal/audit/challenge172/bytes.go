package challenge172

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/pprof/profile"
)

// SiteBytes says where the stock program of a case allocates, by a heap profile
// that records every allocation. Each byte is in exactly one of the four parts,
// and none is dropped: what cannot be given to the site is counted beside it. As
// in internal/coverage, an allocation belongs to its innermost frame outside the
// runtime.
type SiteBytes struct {
	Site      int64 `json:"site"`      // at the site, which is alone on its line
	Ambiguous int64 `json:"ambiguous"` // on the line of the site, which has several allocations
	Program   int64 `json:"program"`   // elsewhere in the challenge directory
	Unmatched int64 `json:"unmatched"` // in the standard library or without a frame of a program
}

func (b SiteBytes) total() int64 { return b.Site + b.Ambiguous + b.Program + b.Unmatched }

// profileSource is added to the main package. The variable is set before those of
// the program, whose files sort behind this one.
const profileSource = `package main

import (
	"os"
	"runtime"
	"runtime/pprof"
)

var _ = func() bool { runtime.MemProfileRate = 1; return true }()

func alloyWriteProfile() {
	runtime.GC()
	f, err := os.Create(os.Getenv("ALLOY_HEAP_PROFILE"))
	if err == nil {
		err = pprof.Lookup("allocs").WriteTo(f, 0)
	}
	if err != nil {
		panic(err)
	}
}
`

const profileFile = "aaa_alloy_profile.go"

// Bytes gives one record for each case. A case that no profile could be made for
// has an incomplete one, with the reason. The records say nothing about a tool.
func (r *Runner) Bytes(cases []Case) []Record {
	work := filepath.Join(r.Work, "bytes")
	replace, failed := map[string]string{}, map[string]string{}
	var programs []Case
	err := os.MkdirAll(work, 0o755)
	for _, c := range cases {
		if c.Test != nil && c.Run == "" {
			continue
		}
		files, e := r.profiled(c, work)
		if e != nil {
			failed[c.ID] = e.Error()
			continue
		}
		for from, to := range files {
			replace[from] = to
		}
		programs = append(programs, c)
	}
	overlay := filepath.Join(work, "overlay.json")
	data, e := json.Marshal(map[string]any{"Replace": replace})
	err = errors.Join(err, e, os.WriteFile(overlay, data, 0o600))
	isolate(programs, func(cs []Case) string {
		res := r.build(cs, work, "-overlay="+overlay)
		if res.err == nil {
			return ""
		}
		if len(cs) == 1 {
			failed[cs[0].ID] = "build: " + res.explain()
		}
		return res.stderr + res.stdout
	})
	return parallel(r.Workers, cases, func(_ int, c Case) []Record {
		rec := r.record("bytes", c, "go", "stock", nil)
		rec.Semantic, rec.ExecutionStatus, rec.Verdict = c.Semantic, Incomplete, NoEvidence
		var got SiteBytes
		if e := errors.Join(err, notEmpty(failed[c.ID])); e != nil {
			rec.Detail = r.scrub(e.Error())
			return []Record{rec}
		}
		out := filepath.Join(work, c.ID+".pprof")
		var res result
		if c.Test != nil && c.Run == "" {
			args := append([]string{"test", "-memprofile=" + out, "-memprofilerate=1", "-o", out + ".test"}, c.Test.Command[2:]...)
			res = r.run(filepath.Join(r.Module, c.Module), r.ToolTimeout, quick, "go", args...)
		} else {
			res = r.run(work, r.RunTimeout, []string{"ALLOY_HEAP_PROFILE=" + out}, filepath.Join(work, c.ID))
		}
		data, e := os.ReadFile(out)
		if e != nil {
			rec.Detail = "no heap profile: " + r.scrub(res.explain())
			return []Record{rec}
		}
		if got, e = r.attribute(c, data); e != nil {
			rec.Detail = r.scrub(e.Error())
			return []Record{rec}
		}
		rec.ExecutionStatus, rec.Verdict, rec.Observed = Unchanged, Pass, got
		return []Record{rec}
	})
}

func notEmpty(s string) error {
	if s == "" {
		return nil
	}
	return errors.New(s)
}

// profiled gives the overlay that makes the main package of a case write a heap
// profile when main ends, also with a panic. No line moves.
func (r *Runner) profiled(c Case, work string) (map[string]string, error) {
	dir, pkg := r.program(c)
	dir = filepath.Join(dir, pkg)
	files, err := os.ReadDir(dir) // a directory may have a name that is a pattern
	if err != nil {
		return nil, err
	}
	for _, d := range files {
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			continue
		}
		name := filepath.Join(dir, d.Name())
		src, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "main" || fn.Body == nil || f.Name.Name != "main" {
				continue
			}
			at := fset.PositionFor(fn.Body.Lbrace, false).Offset + 1
			text := string(src[:at]) + " defer alloyWriteProfile(); " + string(src[at:])
			main, helper := filepath.Join(work, c.ID+".main.txt"), filepath.Join(work, c.ID+".profile.txt")
			return map[string]string{name: main, filepath.Join(dir, profileFile): helper},
				errors.Join(os.WriteFile(main, []byte(text), 0o600), os.WriteFile(helper, []byte(profileSource), 0o600))
		}
	}
	return nil, fmt.Errorf("no func main in %s", dir)
}

// attribute shares the bytes of a profile out.
func (r *Runner) attribute(c Case, data []byte) (SiteBytes, error) {
	var out SiteBytes
	prof, err := profile.ParseData(data)
	if err != nil {
		return out, err
	}
	lines, ambiguous, err := r.siteLines(c)
	if err != nil {
		return out, err
	}
	value := slices.IndexFunc(prof.SampleType, func(t *profile.ValueType) bool { return t.Type == "alloc_space" })
	if value < 0 {
		return out, errors.New("the profile has no alloc_space")
	}
	for _, s := range prof.Sample {
		n, own := s.Value[value], false
		var leaf *profile.Line
		for _, loc := range s.Location {
			for i, l := range loc.Line {
				if l.Function == nil {
					continue
				}
				own = own || strings.HasSuffix(l.Function.Name, "alloyWriteProfile")
				if leaf == nil && !strings.HasPrefix(l.Function.Name, "runtime.") && !strings.HasPrefix(l.Function.Name, "internal/runtime/") {
					leaf = &loc.Line[i]
				}
			}
		}
		if own {
			continue // the profile itself
		}
		file := ""
		if leaf != nil {
			file = leaf.Function.Filename
		}
		in := strings.HasPrefix(file, r.Module+"/") || strings.HasPrefix(file, r.ModPath+"/")
		at := fmt.Sprintf("%s:%d", filepath.Base(file), lineOf(leaf))
		switch {
		case slices.Contains(lines, at) && (in || c.ReportedSite != "") && ambiguous:
			out.Ambiguous += n
		case slices.Contains(lines, at) && (in || c.ReportedSite != ""):
			out.Site += n
		case in:
			out.Program += n
		default:
			out.Unmatched += n
		}
	}
	return out, nil
}

func lineOf(l *profile.Line) int64 {
	if l == nil {
		return 0
	}
	return l.Line
}

// siteLines gives the lines, as FILE:LINE, on which the site allocates, and
// whether something else on them may allocate too. The storage of a growth site
// comes from the appends to its variable.
func (r *Runner) siteLines(c Case) (lines []string, ambiguous bool, err error) {
	file, line, _, err := splitSite(c.Site)
	if err != nil {
		return nil, false, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(r.Module, file), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, false, err
	}
	here := map[int]bool{line: true}
	if c.Strategy == "growth" {
		here = appendLines(fset, f, line)
	}
	for l, n := range allocationsByLine(fset, f) {
		ambiguous = ambiguous || here[l] && n > 1
	}
	for l := range here {
		at := fmt.Sprintf("%s:%d", filepath.Base(file), l)
		if c.ReportedSite != "" {
			name, moved, _, err := splitSite(c.ReportedSite)
			if err != nil {
				return nil, false, err
			}
			at = fmt.Sprintf("%s:%d", filepath.Base(name), moved+l-line)
		}
		lines = append(lines, at)
	}
	return lines, ambiguous, nil
}

// appendLines gives the lines of the appends whose result goes to the variable
// that is declared on line, in the same function.
func appendLines(fset *token.FileSet, f *ast.File, line int) map[int]bool {
	at := func(n ast.Node) int { return fset.PositionFor(n.Pos(), false).Line }
	out := map[int]bool{}
	for _, d := range f.Decls {
		if fset.PositionFor(d.Pos(), false).Line > line || fset.PositionFor(d.End(), false).Line < line {
			continue
		}
		names := map[string]bool{}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				for _, id := range n.Names {
					names[id.Name] = names[id.Name] || at(id) == line
				}
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					id, ok := l.(*ast.Ident)
					if !ok {
						continue
					}
					if n.Tok == token.DEFINE {
						names[id.Name] = names[id.Name] || at(id) == line
					}
					if names[id.Name] && i < len(n.Rhs) && allocations(n.Rhs[i]) > 0 {
						out[at(n.Rhs[i])] = true
					}
				}
			}
			return true
		})
	}
	return out
}

func allocationsByLine(fset *token.FileSet, f *ast.File) map[int]int {
	out := map[int]int{}
	ast.Inspect(f, func(n ast.Node) bool {
		if n != nil && allocation(n) {
			out[fset.PositionFor(n.Pos(), false).Line]++
		}
		return true
	})
	return out
}

func allocations(n ast.Node) (count int) {
	ast.Inspect(n, func(n ast.Node) bool {
		if n != nil && allocation(n) {
			count++
		}
		return true
	})
	return count
}

// allocation reports whether n itself may allocate, by its form alone. It errs
// on the side of yes, which makes a line ambiguous.
func allocation(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.FuncLit:
		return true
	case *ast.UnaryExpr:
		_, ok := n.X.(*ast.CompositeLit)
		return ok && n.Op == token.AND
	case *ast.CompositeLit:
		switch t := n.Type.(type) {
		case *ast.ArrayType:
			return t.Len == nil
		case *ast.MapType:
			return true
		}
	case *ast.CallExpr:
		switch f := n.Fun.(type) {
		case *ast.Ident:
			return slices.Contains([]string{"make", "new", "append", "string"}, f.Name)
		case *ast.ArrayType: // []byte(s)
			return true
		}
	}
	return false
}

// BytesTable says, for each strategy, how much of what its programs allocate is
// at the site, by what the tools did there. The records are those of one run.
func BytesTable(recs []Record) string {
	type row struct {
		programs, profiled int
		SiteBytes
	}
	worst := map[string]string{}
	for _, r := range recs {
		if r.Kind != "rewrite" || r.Mode == "all-flags" {
			continue
		}
		key, what := r.Corpus+"/"+r.Case, outcomeOf(r)
		if old, ok := worst[key]; !ok || slices.Index(outcomes, what) > slices.Index(outcomes, old) {
			worst[key] = what
		}
	}
	rows, missing := map[string]*row{}, map[string]int{}
	found := false
	for _, r := range recs {
		if r.Kind != "bytes" {
			continue
		}
		found = true
		what := worst[r.Corpus+"/"+r.Case]
		if what == "" {
			what = "not asked"
		}
		for _, key := range []string{r.Strategy + " | " + what, r.Strategy + " | all"} {
			if rows[key] == nil {
				rows[key] = &row{}
			}
			t := rows[key]
			t.programs++
			var b SiteBytes
			if data, err := json.Marshal(r.Observed); r.Clean() && err == nil && json.Unmarshal(data, &b) == nil {
				t.profiled++
				t.Site, t.Ambiguous, t.Program, t.Unmatched = t.Site+b.Site, t.Ambiguous+b.Ambiguous, t.Program+b.Program, t.Unmatched+b.Unmatched
			}
		}
		if !r.Clean() {
			missing[firstLine(r.Detail)]++
		}
	}
	if !found {
		return ""
	}
	var b strings.Builder
	b.WriteString("| Strategy | outcome | programs | profiled | bytes | at the site | on a line with several allocations | elsewhere in the program | unmatched |\n|---|---|--:|--:|--:|--:|--:|--:|--:|\n")
	for _, s := range strategies {
		for _, o := range append(slices.Clone(outcomes), "not asked", "all") {
			t := rows[s+" | "+o]
			if t == nil {
				continue
			}
			share := func(n int64) string {
				if t.total() == 0 {
					return "0"
				}
				return fmt.Sprintf("%d (%.1f%%)", n, 100*float64(n)/float64(t.total()))
			}
			fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %s | %s | %s | %s |\n", s, o, t.programs, t.profiled, t.total(), share(t.Site), share(t.Ambiguous), share(t.Program), share(t.Unmatched))
		}
	}
	for _, why := range sortedKeys(missing) {
		fmt.Fprintf(&b, "\n%d programs without a profile: %s\n", missing[why], why)
	}
	return b.String()
}

package challenge172

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The events of a discrepancy (issue #172): which storage a program gets at the
// site, who keeps it, and what the keeper reads later. The stock program and the
// recorded rewrite get the same probes, so the first difference is where the
// rewrite goes wrong. The probes read the running program. No tool of Alloy takes
// part: the rewrite comes from generated.diff of the report.

// Probe is one statement put into the source beside the line Before or After,
// which must occur exactly once in the stock and in the rewritten file.
type Probe struct {
	File, Before, After string
	Kind                string // new, keep or read
	Name, Expr          string // Expr is Name where it is empty
}

// EventSpec says where to look in the program of one report.
type EventSpec struct {
	Report, Dir string
	Program     string // the package below Dir, by default Dir itself
	Test        bool   // run the tests of the package
	// Shows is what the rewrite does wrong. The default is showsReuse; the others
	// say so in the report.
	Shows  string
	Probes []Probe
}

const showsReuse = "made again while kept"

func LoadEventSpecs(path string) ([]EventSpec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var out []EventSpec
	return out, d.Decode(&out)
}

// Events runs the program with probes, as it is and with diff applied, and
// returns both outputs, with the lines that a probe printed first.
func (s EventSpec) Events(repo, work, diff string) (stock, rewritten string, err error) {
	for _, v := range []struct {
		name string
		out  *string
		diff string
	}{{"stock", &stock, ""}, {"rewritten", &rewritten, diff}} {
		if *v.out, err = s.run(filepath.Join(repo, s.Dir), filepath.Join(work, v.name), v.diff); err != nil {
			return "", "", fmt.Errorf("%s, %s program: %w", s.Report, v.name, err)
		}
	}
	return stock, rewritten, nil
}

func (s EventSpec) run(from, to, diff string) (string, error) {
	lines := map[Probe]int{} // of the stock source
	for _, p := range s.Probes {
		_, line, err := p.find(filepath.Join(from, p.File))
		if err != nil {
			return "", err
		}
		lines[p] = line
	}
	if err := copySources(from, to, s.Program != ""); err != nil {
		return "", err
	}
	if s.Program != "" {
		if err := copySources(filepath.Join(from, s.Program), filepath.Join(to, s.Program), false); err != nil {
			return "", err
		}
	}
	mod := run(to, time.Minute, nil, "go", "list", "-m")
	if mod.err != nil {
		return "", mod.err
	}
	if diff != "" {
		if res := run(to, time.Minute, nil, "patch", "-s", "-p1", "-i", diff); res.err != nil {
			return "", fmt.Errorf("the recorded diff does not apply: %s%s", res.stdout, res.stderr)
		}
	}
	for _, p := range slices.Backward(s.Probes) { // the first of two at one line stays the first
		if err := p.insert(filepath.Join(to, p.File), lines[p], strings.TrimSpace(mod.stdout)); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Join(to, probeDir), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(to, probeDir, "probe.go"), []byte(probeSource), 0o600); err != nil {
		return "", err
	}
	args := []string{"run", "./" + s.Program}
	if s.Test {
		args = []string{"test", "-count=1", "."}
	}
	log := filepath.Join(to, "events.txt")
	res := run(to, 2*time.Minute, []string{"ALLOY_EVENT_LOG=" + log, "GOWORK=off"}, "go", args...)
	events, err := os.ReadFile(log)
	if err != nil {
		return "", fmt.Errorf("no events: %s", res.explain())
	}
	return string(events), nil
}

// copySources copies the Go files and the module files of a directory, and what
// is below it unless flat is set.
func copySources(from, to string, flat bool) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if flat && rel != "." {
				return fs.SkipDir
			}
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		if name := d.Name(); !strings.HasSuffix(name, ".go") && name != "go.mod" && name != "go.sum" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o600)
	})
}

// find returns the lines of a file and the number of the one the probe stands at.
func (p Probe) find(file string) ([]string, int, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, 0, err
	}
	at, found := p.Before+p.After, 0
	if p.Before != "" && p.After != "" || at == "" || !slices.Contains([]string{"new", "keep", "read"}, p.Kind) {
		return nil, 0, fmt.Errorf("a probe needs one line and a kind: %+v", p)
	}
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if l != at {
			continue
		}
		if found > 0 {
			return nil, 0, fmt.Errorf("%s has the line %q more than once", p.File, at)
		}
		found = i + 1
	}
	if found == 0 {
		return nil, 0, fmt.Errorf("%s has no line %q", p.File, at)
	}
	return lines, found, nil
}

const probeDir = "alloyprobe"

func (p Probe) insert(file string, stockLine int, module string) error {
	lines, at, err := p.find(file)
	if err != nil {
		return err
	}
	expr := p.Expr
	if expr == "" {
		expr = p.Name
	}
	if p.Before != "" {
		at--
	}
	lines = slices.Insert(lines, at, fmt.Sprintf("alloyprobe.Event(%q, %q, %q, %s)", p.Kind, p.Name, fmt.Sprintf("%s:%d", filepath.Base(p.File), stockLine), expr))
	use := fmt.Sprintf("import %q", module+"/"+probeDir)
	if !slices.Contains(lines, use) {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "package ") })
		lines = slices.Insert(lines, i+1, use)
	}
	return os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o600)
}

// probeSource prints one line for each event. It numbers storage by address and
// keeps all of it alive, so an address never stands for two allocations. Storage
// that a second "new" finds in use again was not allocated anew.
const probeSource = `// Package alloyprobe is made by internal/audit/challenge172/events.go.
package alloyprobe

import (
	"fmt"
	"os"
	"reflect"
	"sync"
	"unsafe"
)

type storage struct {
	start, size uintptr
	made        []int // the events that made it
	alive       unsafe.Pointer
}

type hold struct {
	of   *storage
	made int
}

var (
	mu    sync.Mutex
	all   []*storage
	held  = map[string]hold{}
	count int
	log   *os.File
)

func Event(kind, name, pos string, value any) {
	mu.Lock()
	defer mu.Unlock()
	if log == nil {
		log, _ = os.OpenFile(os.Getenv("ALLOY_EVENT_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}
	count++
	p, size, shown := look(reflect.ValueOf(value))
	n := 0
	for n < len(all) && !(uintptr(p) >= all[n].start && uintptr(p) < all[n].start+all[n].size) {
		n++
	}
	if n == len(all) {
		all = append(all, &storage{start: uintptr(p), size: max(size, 1), alive: p})
	}
	s, note := all[n], ""
	switch kind {
	case "new":
		if len(s.made) > 0 {
			note = fmt.Sprintf(", which event %d made", s.made[len(s.made)-1])
		}
		s.made = append(s.made, count)
	case "keep":
		if h, ok := held[name]; ok && h.of == s {
			count--
			return
		}
		held[name] = hold{s, len(s.made)}
	case "read":
		if h := held[name]; h.of == s && len(s.made) > h.made {
			note = fmt.Sprintf(", MADE AGAIN WHILE KEPT by event %d", s.made[h.made])
		}
	}
	fmt.Fprintf(log, "%2d %-4s %s at %s: storage #%d, %s%s\n", count, kind, name, pos, n+1, shown, note)
}

// look returns the address and the size of what v refers to, and its contents.
func look(v reflect.Value) (unsafe.Pointer, uintptr, string) {
	switch v.Kind() {
	case reflect.Slice:
		shown := fmt.Sprintf("len %d", v.Len())
		if v.Type().Elem().Kind() == reflect.Uint8 {
			b := v.Bytes()
			shown += fmt.Sprintf(", bytes %q", b[:min(len(b), 8)])
		}
		return v.UnsafePointer(), uintptr(v.Cap()) * v.Type().Elem().Size(), shown
	case reflect.String:
		s := v.String()
		return unsafe.Pointer(unsafe.StringData(s)), uintptr(len(s)), fmt.Sprintf("string %q", s[:min(len(s), 8)])
	case reflect.Pointer:
		shown := ""
		switch e := v.Elem(); e.Kind() {
		case reflect.Struct:
			shown = fmt.Sprintf("%s %v", e.Type().Field(0).Name, e.Field(0))
		case reflect.Array:
			shown = fmt.Sprintf("bytes %v", e)
		}
		return v.UnsafePointer(), v.Type().Elem().Size(), shown
	}
	panic("no storage in a " + v.Kind().String())
}
`

// Check reports whether the events show in the rewritten program, and not in the
// stock one, what the report says.
func (s EventSpec) Check(stock, rewritten string) error {
	const again = "MADE AGAIN WHILE KEPT"
	if stock == "" || rewritten == "" {
		return fmt.Errorf("a program without events shows nothing")
	}
	if strings.Contains(stock, again) || strings.Contains(stock, ", which event") {
		return fmt.Errorf("the stock program gets the same storage twice")
	}
	ok := false
	switch s.Shows {
	case "":
		ok = strings.Contains(rewritten, again)
	case "nothing":
		ok = stock == rewritten
	case "old contents":
		ok = !strings.Contains(rewritten, again) && dirty(rewritten) && !dirty(stock)
	case "another length":
		ok = !slices.Equal(lengths(stock), lengths(rewritten))
	default:
		return fmt.Errorf("%q is nothing that events can show", s.Shows)
	}
	if !ok {
		return fmt.Errorf("the events do not show %q", cmp.Or(s.Shows, showsReuse))
	}
	return nil
}

// dirty reports whether storage does not read as zero when it is made.
func dirty(events string) bool {
	for l := range strings.Lines(events) {
		if _, shown, ok := strings.Cut(l, ", bytes "); ok && strings.Contains(l, " new ") {
			shown, _, _ = strings.Cut(strings.TrimPrefix(shown, `"`), `"`)
			if strings.Trim(strings.ReplaceAll(shown, `\x00`, ""), " ") != "" {
				return true
			}
		}
	}
	return false
}

func lengths(events string) []string {
	var out []string
	for l := range strings.Lines(events) {
		if _, n, ok := strings.Cut(l, ", len "); ok {
			n, _, _ = strings.Cut(n, ",")
			out = append(out, strings.TrimSpace(n))
		}
	}
	return out
}

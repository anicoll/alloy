package coverage

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

// Escape diagnostic kinds recognised from `go build -gcflags=-m`.
const (
	EscapeHeap     = "escapes_to_heap"
	EscapeLeaking  = "leaking_param"
	EscapeNoEscape = "does_not_escape"
	EscapeInline   = "inline"
)

// EscapeDiagnostic is one parsed compiler escape/inlining line.
type EscapeDiagnostic struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Message string `json:"message"`
	Kind    string `json:"kind"`
	// Path keeps the package directory: as printed in a captured file
	// (relative to the build directory), or absolute when the compiler was
	// run here. File is its base name.
	Path string `json:"-"`
}

// EscapeInfo summarises the compiler diagnostics fused into a
// coverage report. Counts are over parsed diagnostics; matched /
// ambiguous / unmatched describe attribution to static sites.
type EscapeInfo struct {
	Source       string `json:"source"` // file path, or "auto (go build -gcflags=-m)"
	Total        int    `json:"total"`
	Heap         int    `json:"escapes_to_heap"`
	Leaking      int    `json:"leaking_param"`
	NoEscape     int    `json:"does_not_escape"`
	Inline       int    `json:"inline"`
	Matched      int    `json:"matched_diagnostics"`
	Ambiguous    int    `json:"ambiguous_diagnostics"`
	Unmatched    int    `json:"unmatched_diagnostics"`
	MatchedSites int    `json:"matched_sites"`
}

var escapeLineRe = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+): (.*)$`)

// ParseEscapeDiagnostics parses `go build -gcflags=-m` output,
// keeping escape-relevant and inlining lines. Package headers (# ...)
// and other compiler notes are ignored.
func ParseEscapeDiagnostics(r io.Reader) ([]EscapeDiagnostic, error) {
	var out []EscapeDiagnostic
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := escapeLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		msg := strings.TrimSpace(m[4])
		kind := classifyEscape(msg)
		if kind == "" {
			continue
		}
		ln, err1 := strconv.Atoi(m[2])
		col, err2 := strconv.Atoi(m[3])
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, EscapeDiagnostic{
			File: filepath.Base(m[1]), Path: m[1], Line: ln, Col: col, Message: msg, Kind: kind,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func classifyEscape(msg string) string {
	switch {
	case strings.HasPrefix(msg, "can inline"), strings.HasPrefix(msg, "inlining call"):
		return EscapeInline
	case strings.Contains(msg, "does not escape"):
		return EscapeNoEscape
	case strings.Contains(msg, "leaking param"):
		return EscapeLeaking
	case strings.Contains(msg, "escapes to heap"), strings.Contains(msg, "moved to heap"):
		return EscapeHeap
	}
	return ""
}

// loadEscapeDiagnostics reads diagnostics from a captured file, or
// runs the compiler when source is "auto".
func loadEscapeDiagnostics(prog *load.Program, source string) ([]EscapeDiagnostic, string, error) {
	if source != "auto" {
		f, err := os.Open(source)
		if err != nil {
			return nil, "", err
		}
		defer f.Close()
		diags, err := ParseEscapeDiagnostics(f)
		return diags, source, err
	}
	diags, err := runCompilerEscape(prog)
	return diags, "auto (go build -gcflags=-m)", err
}

// escapeBuildTimeout bounds the `go build -gcflags=-m` run.
const escapeBuildTimeout = 5 * time.Minute

func runCompilerEscape(prog *load.Program) ([]EscapeDiagnostic, error) {
	tmpDir, err := os.MkdirTemp("", "golife-escape-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	args := append([]string{"build"}, prog.Options.BuildFlags...)
	// The build cache replays -m output with paths relative to whichever
	// directory first filled it. -trimpath makes them
	// "importpath/file.go", which resolveDiagnosticPaths maps back.
	args = append(args, "-trimpath", "-gcflags=-m")
	// go build writes executables only for main packages: -o must be a
	// directory (trailing separator) when there are several packages, and
	// is an error when none is a main package. Pass it only when the
	// patterns match at least one main package; library outputs are
	// discarded either way, and every package is still compiled with -m.
	dirs, hasMain, err := listPackageDirs(prog)
	if err != nil {
		return nil, err
	}
	if hasMain {
		args = append(args, "-o", tmpDir+string(filepath.Separator))
	}
	args = append(args, prog.Options.Patterns...)
	// Bounded: a wedged build must fail this analysis, not hang the caller.
	ctx, cancel := context.WithTimeout(context.Background(), escapeBuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = prog.Options.Dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("compiler escape run: timed out after %v and was killed", escapeBuildTimeout)
		}
		// Diagnostics are emitted even when the build ultimately
		// fails (e.g. -o unsuitable for the package kind); surface
		// them if we got any, otherwise report the failure.
		diags, perr := ParseEscapeDiagnostics(bytes.NewReader(stderr.Bytes()))
		if perr != nil || len(diags) == 0 {
			return nil, fmt.Errorf("compiler escape run: %v: %s", err, strings.TrimSpace(stderr.String()))
		}
		return resolveDiagnosticPaths(diags, dirs)
	}
	diags, err := ParseEscapeDiagnostics(bytes.NewReader(stderr.Bytes()))
	if err != nil {
		return nil, err
	}
	return resolveDiagnosticPaths(diags, dirs)
}

// resolveDiagnosticPaths replaces each -trimpath diagnostic path with the
// absolute file name, using dirs from listPackageDirs. A heap diagnostic
// that cannot be placed is an error: dropping it would make its allocation
// look stack-kept.
func resolveDiagnosticPaths(diags []EscapeDiagnostic, dirs map[string]string) ([]EscapeDiagnostic, error) {
	for i, d := range diags {
		p := filepath.ToSlash(d.Path)
		if filepath.IsAbs(d.Path) {
			continue
		}
		if file, ok := packageFile(p, dirs); ok {
			diags[i].Path = file
			continue
		}
		// cgo's generated files have no source on disk to attribute to.
		if strings.HasPrefix(p, "_cgo_") || strings.HasPrefix(p, "<") {
			continue
		}
		// Packages named as .go files are not trimmed; they share one
		// directory.
		if dir, ok := dirs[commandLinePackage]; ok {
			diags[i].Path = filepath.Join(dir, d.File)
			continue
		}
		if d.Kind == EscapeHeap {
			return nil, fmt.Errorf("compiler escape run: cannot map diagnostic %s:%d:%d to a package directory", d.Path, d.Line, d.Col)
		}
	}
	return diags, nil
}

// packageFile joins p to the directory of its longest listed prefix; a
// relative //line directive can name a file below the package directory.
func packageFile(p string, dirs map[string]string) (string, bool) {
	for prefix := path.Dir(p); prefix != "." && prefix != "/"; prefix = path.Dir(prefix) {
		if dir, ok := dirs[prefix]; ok {
			return filepath.Join(dir, strings.TrimPrefix(p, prefix+"/")), true
		}
	}
	return "", false
}

const commandLinePackage = "command-line-arguments"

var sitePosRe = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)$`)

func fullPosKey(position string) (string, bool) {
	m := sitePosRe.FindStringSubmatch(strings.TrimSpace(position))
	if m == nil {
		return "", false
	}
	return filepath.Base(m[1]) + ":" + m[2] + ":" + m[3], true
}

func diagKey(d EscapeDiagnostic) string {
	return d.File + ":" + strconv.Itoa(d.Line) + ":" + strconv.Itoa(d.Col)
}

// attributeEscapeDiagnostics attaches matching diagnostics to site
// attributions (exact file:line:col) and fills rep.EscapeInfo.
func (rep *Report) attributeEscapeDiagnostics(source string, diags []EscapeDiagnostic, sites []lifetime.SiteReport, attributions []SiteAttribution) {
	info := &EscapeInfo{Source: source, Total: len(diags)}
	index := map[string][]int{}
	for i := range sites {
		if key, ok := fullPosKey(sites[i].Position); ok {
			index[key] = append(index[key], i)
		}
	}
	matchedSites := map[int]bool{}
	for _, d := range diags {
		switch d.Kind {
		case EscapeHeap:
			info.Heap++
		case EscapeLeaking:
			info.Leaking++
		case EscapeNoEscape:
			info.NoEscape++
		case EscapeInline:
			info.Inline++
		}
		matches := index[diagKey(d)]
		switch len(matches) {
		case 0:
			info.Unmatched++
		case 1:
			info.Matched++
			matchedSites[matches[0]] = true
			attributions[matches[0]].EscapeDiagnostics = append(attributions[matches[0]].EscapeDiagnostics, d.Message)
		default:
			info.Ambiguous++
		}
	}
	info.MatchedSites = len(matchedSites)
	rep.EscapeInfo = info
}

// HeapPosition is a source position the compiler reports as allocated on
// the heap (escapes to heap, or a variable moved to the heap).
type HeapPosition struct {
	File string
	Line int
	Col  int
}

// CompilerHeapPositions runs the compiler's escape analysis over the
// program and returns every position it allocates on the heap, with absolute
// file names. A site absent from the result is allocated on the stack (or
// eliminated) by the stock toolchain, so reusing it saves nothing.
func CompilerHeapPositions(prog *load.Program) ([]HeapPosition, error) {
	diags, err := CompilerEscape(prog)
	if err != nil {
		return nil, err
	}
	return HeapPositions(prog, diags), nil
}

// CompilerEscape runs `go build -gcflags=-m` over the program.
func CompilerEscape(prog *load.Program) ([]EscapeDiagnostic, error) {
	return runCompilerEscape(prog)
}

// HeapPositions is CompilerHeapPositions over diagnostics already in hand.
func HeapPositions(prog *load.Program, diags []EscapeDiagnostic) []HeapPosition {
	base := prog.Options.Dir
	if base == "" {
		base, _ = os.Getwd()
	}
	base, _ = filepath.Abs(base)
	var out []HeapPosition
	for _, d := range diags {
		if d.Kind != EscapeHeap {
			continue
		}
		f := d.Path
		if f == "" {
			f = d.File
		}
		if !filepath.IsAbs(f) {
			f = filepath.Join(base, f)
		}
		out = append(out, HeapPosition{File: filepath.Clean(f), Line: d.Line, Col: d.Col})
	}
	return out
}

// listPackageDirs maps the path prefix -trimpath gives each package in the
// build (its import path, or module@version/subdirectory for a versioned,
// replaced or vendored dependency) to its directory, and reports whether
// there is a main package (only a pattern can match one). A failing go list
// fails the escape run (closed).
func listPackageDirs(prog *load.Program) (map[string]string, bool, error) {
	args := append([]string{"list"}, prog.Options.BuildFlags...)
	args = append(args, "-deps", "-f", "{{.Name}}\t{{.ImportPath}}\t{{.Dir}}{{with .Module}}\t{{.Path}}\t{{.Version}}{{end}}")
	args = append(args, prog.Options.Patterns...)
	ctx, cancel := context.WithTimeout(context.Background(), escapeBuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = prog.Options.Dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, fmt.Errorf("compiler escape run: go list timed out after %v and was killed", escapeBuildTimeout)
		}
		return nil, false, fmt.Errorf("compiler escape run: go list: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	dirs, hasMain := map[string]string{}, false
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 3 {
			continue
		}
		key := f[1]
		if len(f) == 5 && f[4] != "" {
			key = f[3] + "@" + f[4] + strings.TrimPrefix(f[1], f[3])
		}
		dirs[key] = f[2]
		hasMain = hasMain || f[0] == "main"
	}
	return dirs, hasMain, nil
}

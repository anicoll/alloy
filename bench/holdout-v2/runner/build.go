package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// reuseFlags is the single E flag set of PROTOCOL.md.
var reuseFlags = []string{"-typed", "-growth", "-slots", "-regions"}

// Build is one binary.
type Build struct {
	Binary         string  `json:"binary"`
	SHA256         string  `json:"sha256"`
	CompileSeconds float64 `json:"compile_seconds"`
}

// Reuse is one golife invocation: its report is configuration D's record.
type Reuse struct {
	Args    []string        `json:"args"`
	Error   string          `json:"error,omitempty"`
	Seconds float64         `json:"seconds"`
	Report  json.RawMessage `json:"report,omitempty"`
}

// Built is everything produced for one workload before the first block.
type Built struct {
	Dir       string           `json:"dir"`
	Builds    map[string]Build `json:"builds"`
	Reuse     []Reuse          `json:"reuse,omitempty"`
	Overlay   string           `json:"overlay,omitempty"`
	Rewritten []string         `json:"rewritten_files,omitempty"`
	// Correctness lists failures of PROTOCOL.md's correctness criteria.
	Correctness []string `json:"correctness_failures,omitempty"`
}

func goCommand(dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return out, err
}

func goBuild(dir string, env, flags []string, bin string, fresh bool, extra ...string) (Build, error) {
	args := append([]string{"build", "-o", bin}, flags...)
	if fresh {
		args = append(args, "-a") // so that compile time is not a cache hit
	}
	args = append(append(args, extra...), ".")
	start := time.Now()
	if _, err := goCommand(dir, env, args...); err != nil {
		return Build{}, err
	}
	secs := time.Since(start).Seconds()
	sum, err := fileSHA256(bin)
	return Build{Binary: bin, SHA256: sum, CompileSeconds: secs}, err
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type overlayFile struct {
	Replace map[string]string
}

func writeOverlayFile(path string, replace map[string]string) error {
	b, err := json.Marshal(overlayFile{Replace: replace})
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// transform runs golife over all targets at once; if that fails, once per
// package, merging the overlays of those that succeed (PROTOCOL.md).
func transform(golife, work, out string, targets []string, env []string) (runs []Reuse, replace map[string]string) {
	replace = map[string]string{}
	invoke := func(name string, pkgs []string) bool {
		dir := filepath.Join(out, name)
		args := append(append([]string{"reuse"}, reuseFlags...), "-format=json", "-dir", work, "-out", dir)
		args = append(args, pkgs...)
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(golife, args...)
		cmd.Env, cmd.Stdout, cmd.Stderr = env, &stdout, &stderr
		start := time.Now()
		err := cmd.Run()
		r := Reuse{Args: args, Seconds: time.Since(start).Seconds()}
		if json.Valid(stdout.Bytes()) {
			r.Report = json.RawMessage(bytes.Clone(stdout.Bytes()))
		}
		if err == nil {
			var o overlayFile
			b, rerr := os.ReadFile(filepath.Join(dir, "overlay.json"))
			switch {
			case os.IsNotExist(rerr): // nothing was rewritten
			case rerr != nil:
				err = rerr
			default:
				if err = json.Unmarshal(b, &o); err == nil {
					for k, v := range o.Replace {
						replace[k] = v
					}
				}
			}
		}
		if err != nil {
			r.Error = fmt.Sprintf("%v: %s", err, stderr.String())
		}
		runs = append(runs, r)
		return err == nil
	}
	if invoke("all", targets) {
		return runs, replace
	}
	for i, p := range targets {
		invoke(fmt.Sprintf("pkg%d", i), []string{p})
	}
	return runs, replace
}

// passing returns the tests that pass, as "package.Test".
func passing(dir string, env []string, extra []string, pkgs ...string) (map[string]bool, string) {
	args := append(append([]string{"test", "-json", "-count=1"}, extra...), pkgs...)
	cmd := exec.Command("go", args...)
	cmd.Dir, cmd.Env = dir, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	pass := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(nil, 1<<26)
	for sc.Scan() {
		var e struct{ Action, Package, Test string }
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Action == "pass" {
			pass[e.Package+"."+e.Test] = true // Test "" is the package
		}
	}
	msg := ""
	if err != nil {
		msg = fmt.Sprintf("%v: %s", err, stderr.String())
	}
	return pass, msg
}

// lost lists what passed under A and does not pass under E.
func lost(a, e map[string]bool) []string {
	var out []string
	for t := range a {
		if !e[t] {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// upstreamTests compares the upstream tests of each rewritten package, run in
// the copied module, with and without the overlay.
func upstreamTests(env []string, mods map[string]string, overlay string, rewritten []string) (failures []string) {
	for module, root := range mods {
		var pkgs []string
		for _, f := range rewritten {
			rel, err := filepath.Rel(root, filepath.Dir(f))
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			if p := "./" + filepath.ToSlash(rel); !slices.Contains(pkgs, p) {
				pkgs = append(pkgs, p)
			}
		}
		if len(pkgs) == 0 {
			continue
		}
		testEnv := append(slices.Clone(env), "GOFLAGS=-mod=mod")
		a, aErr := passing(root, testEnv, nil, pkgs...)
		e, _ := passing(root, testEnv, []string{"-overlay=" + overlay}, pkgs...)
		if len(a) == 0 {
			failures = append(failures, fmt.Sprintf("%s: upstream tests could not be run under A, so the criterion is unchecked: %s", module, aErr))
		}
		for _, t := range lost(a, e) {
			failures = append(failures, "upstream test passes under A but not under E: "+t)
		}
	}
	return failures
}

// buildWorkload makes A, A' and, when golife is set, E.
func buildWorkload(c Config, m *Manifest, w Workload, root, golife string, env []string) (*Built, error) {
	work, mods, err := prepare(root, filepath.Dir(c.Manifest), c.Harness, w, env)
	if err != nil {
		return nil, err
	}
	bin := filepath.Join(root, "bin", w.Name)
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return nil, err
	}
	b := &Built{Dir: work, Builds: map[string]Build{}}
	fresh := !c.DryRun
	if b.Builds["A"], err = goBuild(work, env, m.Build.Flags, filepath.Join(bin, "A"), fresh); err != nil {
		return nil, err
	}
	empty := filepath.Join(bin, "empty-overlay.json")
	if err := writeOverlayFile(empty, map[string]string{}); err != nil {
		return nil, err
	}
	if b.Builds["A'"], err = goBuild(work, env, m.Build.Flags, filepath.Join(bin, "A-prime"), fresh, "-overlay="+empty); err != nil {
		return nil, err
	}
	if _, err := goCommand(work, env, "test", "-count=1", "./..."); err != nil {
		b.Correctness = append(b.Correctness, "workload test fails under stock: "+err.Error())
	}
	if golife == "" {
		return b, nil
	}
	runs, replace := transform(golife, work, filepath.Join(bin, "golife"), w.Targets, env)
	b.Reuse = runs
	b.Overlay = filepath.Join(bin, "e-overlay.json")
	if err := writeOverlayFile(b.Overlay, replace); err != nil {
		return nil, err
	}
	for f := range replace {
		b.Rewritten = append(b.Rewritten, f)
	}
	sort.Strings(b.Rewritten)
	if b.Builds["E"], err = goBuild(work, env, m.Build.Flags, filepath.Join(bin, "E"), fresh, "-overlay="+b.Overlay); err != nil {
		// A build failure under E counts against the workload.
		delete(b.Builds, "E")
		b.Correctness = append(b.Correctness, "E does not build: "+err.Error())
		return b, nil
	}
	if _, err := goCommand(work, env, "test", "-count=1", "-overlay="+b.Overlay, "./..."); err != nil {
		b.Correctness = append(b.Correctness, "workload test fails with the E overlay: "+err.Error())
	}
	b.Correctness = append(b.Correctness, upstreamTests(env, mods, b.Overlay, b.Rewritten)...)
	return b, nil
}

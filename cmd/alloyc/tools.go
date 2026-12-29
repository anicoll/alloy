package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/driver"
	"github.com/anicoll/alloy/parser"
	"github.com/anicoll/alloy/target"
)

// version is the fallback for a plain "go build" from a clone, where no
// release information is embedded. Release builds stamp releaseVersion with
// -ldflags -X main.releaseVersion=<version> (see .github/workflows/release.yml);
// a "go install ...@vX.Y.Z" build reports the module version instead.
var version = "0.1.0"
var releaseVersion string

func versionLine() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return formatVersion(releaseVersion, nil)
	}
	return formatVersion(releaseVersion, info)
}

// formatVersion picks the most specific version available: the release
// stamp, then an exact module release (go install ...@vX.Y.Z), then the
// commit of a pseudo-version (go install ...@<commit>) or a local build
// (vcs.revision), then the fallback.
func formatVersion(stamped string, info *debug.BuildInfo) string {
	if stamped != "" {
		return "alloyc version " + strings.TrimPrefix(stamped, "v")
	}
	if info != nil {
		if v := strings.TrimPrefix(info.Main.Version, "v"); isReleaseVersion(v) {
			return "alloyc version " + v
		}
		if hash := commitHash(info.Main.Version); hash != "" {
			return "alloyc version " + version + " (" + hash + ")"
		}
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				rev := s.Value
				if len(rev) > 12 {
					rev = rev[:12]
				}
				return "alloyc version " + version + " (" + rev + ")"
			}
		}
	}
	return "alloyc version " + version
}

// isReleaseVersion reports whether v is exactly X.Y.Z, a release tag, as
// opposed to a pseudo-version or "(devel)".
func isReleaseVersion(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// commitHash extracts the commit from a pseudo-version such as
// v0.0.0-20260101000000-abcdef0123456, or "" if v is not one.
func commitHash(v string) string {
	i := strings.LastIndexByte(v, '-')
	if i < 0 {
		return ""
	}
	hash := v[i+1:]
	if len(hash) < 7 {
		return ""
	}
	for _, c := range hash {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ""
		}
	}
	if len(hash) > 12 {
		hash = hash[:12]
	}
	return hash
}

// flags makes the flag set of one command; it prints help on -h.
func flags(name, help string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintf(f.Output(), "usage: %s\n", help)
		f.PrintDefaults()
	}
	return f
}

// parseArgs lets flags come before and after the paths.
func parseArgs(f *flag.FlagSet, args []string) ([]string, int) {
	var paths []string
	for {
		if err := f.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, 0
			}
			return nil, 2
		}
		args = f.Args()
		if len(args) == 0 {
			return paths, -1
		}
		paths, args = append(paths, args[0]), args[1:]
	}
}

func fmtCmd(args []string) int {
	f := flags("fmt", "alloyc fmt [-w] [-check] [file.alloy | dir ...]\nWith no flag the formatted source is printed.")
	write := f.Bool("w", false, "rewrite the files")
	check := f.Bool("check", false, "list files that aren't formatted and exit with status 1 if there are any")
	paths, code := parseArgs(f, args)
	if code >= 0 {
		return code
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	status := 0
	one := func(path string) {
		src, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "alloyc:", err)
			status = 1
			return
		}
		var d diag.List
		d.Source = func(string) ([]byte, bool) { return src, true }
		out, err := parser.Format(path, src, &d)
		if err != nil {
			if d.HasErrors() {
				d.Print(os.Stderr)
			} else {
				fmt.Fprintln(os.Stderr, err)
			}
			status = 1
			return
		}
		changed := !bytes.Equal(src, out)
		switch {
		case *check:
			if changed {
				fmt.Println(path)
				status = 1
			}
		case *write:
			if changed {
				if err := os.WriteFile(path, out, 0o644); err != nil {
					fmt.Fprintln(os.Stderr, "alloyc:", err)
					status = 1
				}
			}
		default:
			os.Stdout.Write(out)
		}
	}
	for _, p := range paths {
		p = strings.TrimSuffix(p, "/...")
		err := filepath.WalkDir(p, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() && path != p && strings.HasPrefix(e.Name(), ".") {
				return filepath.SkipDir
			}
			if !e.IsDir() && (path == p || strings.HasSuffix(path, ".alloy")) {
				one(path)
			}
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "alloyc:", err)
			status = 1
		}
	}
	return status
}

// joinedLevels lets test take -O2 as run and build write it.
func joinedLevels(args []string) []string {
	out := slices.Clone(args)
	for i, a := range out {
		if len(a) == 3 && strings.HasPrefix(a, "-O") && a[2] >= '0' && a[2] <= '3' {
			out[i] = "-O=" + a[2:]
		}
	}
	return out
}

func testCmd(args []string, stdout, stderr io.Writer) int {
	f := flags("test", "alloyc test [-v] [-run name] [-parallel n] [-bench name] [-inputs n] [-target] [-replay token] [-seed n] [dir | dir/...]")
	verbose := f.Bool("v", false, "print every test and what it logs")
	only := f.String("run", "", "only tests whose name contains this")
	timeout := f.Duration("timeout", time.Minute, "time limit of one test")
	parallel := f.Int("parallel", 1, "how many tests may run at once")
	bench := f.String("bench", "", "also time the benchmarks whose name contains this (. for all)")
	benchtime := f.Duration("benchtime", time.Second, "how long to time each benchmark")
	inputs := f.Int("inputs", 100, "inputs to try for each property check")
	replay := f.String("replay", "", "replay token from a failing property check")
	seed := f.Uint64("seed", 0, "scheduler seed for property checks (ALLOY_SCHED_SEED in the environment wins)")
	targetFlag := f.String("target", "", "build the tests for one system: linux or darwin, amd64 or arm64, or os/arch")
	opt := f.Int("O", -1, "optimisation level, 0 to 3 (default 1, or 3 with -bench)")
	paths, code := parseArgs(f, joinedLevels(args))
	if code >= 0 {
		return code
	}
	parsedTarget, err := target.Parse(*targetFlag, target.Host())
	if *targetFlag == "" {
		parsedTarget, err = driver.ResolveTarget("")
	}
	if err != nil {
		fmt.Fprintln(stderr, "alloyc:", err)
		return 2
	}
	if *inputs < 1 {
		fmt.Fprintln(stderr, "alloyc: -inputs must be at least 1")
		return 1
	}
	if *replay != "" {
		if _, _, err := driver.DecodeToken(*replay); err != nil {
			fmt.Fprintln(stderr, "alloyc:", err)
			return 1
		}
	}
	if *opt < 0 {
		*opt = 1
		if *bench != "" {
			*opt = 3
		}
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	var dirs []string
	for _, p := range paths {
		if root, ok := strings.CutSuffix(p, "/..."); ok {
			found, err := driver.TestDirs(root, parsedTarget)
			if err != nil {
				fmt.Fprintln(stderr, "alloyc:", err)
				return 1
			}
			dirs = append(dirs, found...)
			continue
		}
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			fmt.Fprintf(stderr, "alloyc: test takes a directory, and %s isn't one\n", p)
			return 1
		}
		found, _ := filepath.Glob(filepath.Join(p, "*_test.alloy"))
		hasTest := false
		for _, name := range found {
			if target.Source(filepath.Base(name), &parsedTarget, true) {
				hasTest = true
				break
			}
		}
		if !hasTest {
			fmt.Fprintf(stdout, "?   \t%s\t[no test files]\n", p)
			continue
		}
		dirs = append(dirs, p)
	}
	status := 0
	for _, d := range dirs {
		abs, err := filepath.Abs(d)
		if err != nil {
			abs = d
		}
		o := driver.Options{Input: abs, Opt: *opt, CPU: "native", Stdout: stdout, Stderr: stderr, Target: *targetFlag}
		ok, err := driver.Test(o, driver.TestOptions{Run: *only, Verbose: *verbose, Timeout: *timeout,
			Parallel: *parallel, Bench: *bench, BenchTime: *benchtime,
			Inputs: *inputs, Replay: *replay, Seed: *seed})
		if err != nil {
			if !errors.Is(err, driver.ErrDiagnostics) {
				fmt.Fprintln(stderr, "alloyc:", err)
			}
			fmt.Fprintf(stdout, "FAIL\t%s [build failed]\n", abs)
		}
		if !ok {
			status = 1
		}
	}
	return status
}

const helloMain = `package main

import (
	"args"
	"fmt"
)

func greeting(name string, loud bool) string {
	if loud {
		return "HELLO, " + name + "!"
	}
	return "Hello, " + name + "!"
}

func main() {
	p := args.New("%s", "Say hello.")
	p.Usage("[name]")
	p.Bool("loud", false, "shout")
	cl := p.MustParse()

	name := "world"
	rest := cl.Args()
	if len(rest) > 0 {
		name = rest[0].clone()
	}
	fmt.Println(greeting(name, cl.BoolValue("loud")))
}
`

const helloTest = `package main

import "testing"

func TestGreeting(t mut testing.T) {
	got := greeting("Ann", false)
	if got != "Hello, Ann!" {
		t.Errorf("greeting = %q", got)
	}
}
`

func newCmd(args []string) int {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(os.Stderr, "usage: alloyc new NAME\nCreates the directory NAME with a program and a test.")
		return 2
	}
	dir := args[0]
	name := filepath.Base(dir)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		fmt.Fprintf(os.Stderr, "alloyc: %s exists and is not empty\n", dir)
		return 1
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "alloyc:", err)
		return 1
	}
	quoted := fmt.Sprintf("%q", name)
	files := map[string]string{
		"main.alloy":      strings.Replace(helloMain, `"%s"`, quoted, 1),
		"main_test.alloy": helloTest,
		".gitignore":      "/" + name + "\n",
	}
	for file, text := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "alloyc:", err)
			return 1
		}
	}
	fmt.Printf("created %s\n\n  cd %s\n  alloyc run .\n  alloyc test\n", dir, dir)
	return 0
}

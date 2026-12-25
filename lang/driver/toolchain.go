package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/anicoll/alloy/lang"
	"github.com/anicoll/alloy/lang/codegen"
)

// toolchain is clang plus the flags every object is built with.
type toolchain struct {
	cc, version string
	opt         int
	debug       bool
	flags       []string // shared by the runtime, the program and the link
	lld         bool
	sanitize    string
	noLTO       bool
}

const minClangMajor = 18

// clangMajor returns the major version from "clang --version" output, e.g.
// "Ubuntu clang version 18.1.3" or "clang version 23.1.5".
func clangMajor(out string) (int, bool) {
	m := regexp.MustCompile(`(?i)clang version (\d+)`).FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	major, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return major, true
}

func newToolchain(o Options) (*toolchain, error) {
	name := os.Getenv("ALLOYC_CC")
	if name == "" {
		name = "clang"
	}
	cc, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("C compiler %q not found: alloyc needs clang %d or later to build programs; install it (e.g. sudo apt-get install clang-%d lld-%d) or set ALLOYC_CC to a clang %d or later binary", name, minClangMajor, minClangMajor, minClangMajor, minClangMajor)
	}
	v, err := exec.Command(cc, "--version").Output()
	if err != nil {
		return nil, fmt.Errorf("%s --version: %w", cc, err)
	}
	if major, ok := clangMajor(string(v)); !ok || major < minClangMajor {
		found := "unknown version"
		if ok {
			found = fmt.Sprintf("version %d", major)
		}
		return nil, fmt.Errorf("%s is %s: alloyc needs clang %d or later; install clang-%d (e.g. sudo apt-get install clang-%d lld-%d) or set ALLOYC_CC to a clang %d or later binary", cc, found, minClangMajor, minClangMajor, minClangMajor, minClangMajor, minClangMajor)
	}
	t := &toolchain{cc: cc, version: string(v), opt: o.Opt, debug: o.Debug, sanitize: o.Sanitize, noLTO: o.NoLTO}
	_, err = exec.LookPath("ld.lld")
	t.lld = err == nil && runtime.GOOS == "linux"
	t.flags = []string{fmt.Sprintf("-O%d", o.Opt), "-fno-pie", "-pthread", "-fomit-frame-pointer"}
	cpuFlag := "-march="
	if runtime.GOARCH == "arm64" {
		cpuFlag = "-mcpu="
	}
	if runtime.GOARCH == "amd64" {
		// LLVM counts on fast gather instructions. Since the fixes for Downfall they
		// are slow on many Intel CPUs, and never were fast on AMD's: a loop with
		// one took twice as long as without vectors.
		t.flags = append(t.flags, "-mno-gather")
	}
	if o.CPU != "" && o.CPU != "baseline" {
		t.flags = append(t.flags, cpuFlag+o.CPU)
	}
	if o.Debug {
		t.flags = append(t.flags, "-g")
	}
	if o.Sanitize != "" {
		t.flags = append(t.flags, "-fsanitize="+o.Sanitize, "-fno-omit-frame-pointer")
	}
	return t, nil
}

// lto reports whether the runtime is linked as bitcode so that it inlines.
// -O1 is for quick builds: it goes without, which halves the time.
func (t *toolchain) lto() bool {
	return !t.noLTO && t.sanitize == "" && t.opt > 1 && (t.lld || runtime.GOOS == "darwin")
}

func (t *toolchain) run(args ...string) error {
	out, err := exec.Command(t.cc, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", t.cc, strings.Join(args, " "), err, out)
	}
	return nil
}

var (
	reLayout   = regexp.MustCompile(`(?m)^target datalayout = "(.*)"$`)
	reTriple   = regexp.MustCompile(`(?m)^target triple = "(.*)"$`)
	reCPU      = regexp.MustCompile(`"target-cpu"="([^"]*)"`)
	reFeatures = regexp.MustCompile(`"target-features"="([^"]*)"`)
)

func (t *toolchain) sources() (names []string, data map[string][]byte, err error) {
	data = map[string][]byte{}
	entries, err := fs.ReadDir(lang.Runtime, "runtime")
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		switch path.Ext(e.Name()) {
		case ".c", ".h", ".S":
			b, err := fs.ReadFile(lang.Runtime, "runtime/"+e.Name())
			if err != nil {
				return nil, nil, err
			}
			names = append(names, e.Name())
			data[e.Name()] = b
		}
	}
	return names, data, nil
}

// prepare compiles the runtime once per compiler and flags into the user cache
// and asks clang what it puts on functions for this target.
func (t *toolchain) prepare() (objs []string, o codegen.Options, err error) {
	names, data, err := t.sources()
	if err != nil {
		return nil, o, err
	}
	h := sha256.New()
	fmt.Fprintln(h, "v1", t.version, t.flags, t.lto())
	if strings.Contains(strings.Join(t.flags, " "), "=native") {
		// "native" means something else on another machine sharing the cache.
		cpu, _ := os.ReadFile("/proc/cpuinfo")
		for _, l := range strings.Split(string(cpu), "\n") {
			if strings.HasPrefix(l, "flags") || strings.HasPrefix(l, "model name") {
				fmt.Fprintln(h, l)
				if strings.HasPrefix(l, "flags") {
					break
				}
			}
		}
	}
	for _, n := range names {
		fmt.Fprintf(h, "%s %d\n%s", n, len(data[n]), data[n])
	}
	root, err := os.UserCacheDir()
	if err != nil {
		root = os.TempDir()
	}
	root = filepath.Join(root, "alloyc")
	dir := filepath.Join(root, hex.EncodeToString(h.Sum(nil))[:24])
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := t.compileRuntime(root, dir, names, data); err != nil {
			return nil, o, err
		}
		pruneRuntimes(root)
	}
	now := time.Now()
	_ = os.Chtimes(dir, now, now) // in use: see pruneRuntimes
	for _, n := range names {
		if ext := path.Ext(n); ext != ".h" {
			objs = append(objs, filepath.Join(dir, n+".o"))
		}
	}
	probe, err := os.ReadFile(filepath.Join(dir, "probe.ll"))
	if err != nil {
		return nil, o, err
	}
	find := func(re *regexp.Regexp) string {
		if m := re.FindSubmatch(probe); m != nil {
			return string(m[1])
		}
		return ""
	}
	o = codegen.Options{DataLayout: find(reLayout), Triple: find(reTriple), CPU: find(reCPU), Features: find(reFeatures)}
	return objs, o, nil
}

func (t *toolchain) compileRuntime(root, dir string, names []string, data map[string][]byte) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, "build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(tmp, n), data[n], 0o644); err != nil {
			return err
		}
	}
	for _, n := range names {
		ext := path.Ext(n)
		if ext == ".h" {
			continue
		}
		args := append([]string{}, t.flags...)
		if ext == ".c" && t.lto() {
			args = append(args, "-flto=full")
		}
		args = append(args, "-c", filepath.Join(tmp, n), "-o", filepath.Join(tmp, n+".o"))
		if err := t.run(args...); err != nil {
			return fmt.Errorf("compiling the runtime: %w", err)
		}
	}
	probe := filepath.Join(tmp, "probe.c")
	if err := os.WriteFile(probe, []byte("void probe(void) {}\n"), 0o644); err != nil {
		return err
	}
	if err := t.run(append(append([]string{}, t.flags...), "-S", "-emit-llvm", probe, "-o", filepath.Join(tmp, "probe.ll"))...); err != nil {
		return err
	}
	// Another alloyc may have got there first; its result is as good.
	if err := os.Rename(tmp, dir); err != nil {
		if _, e := os.Stat(dir); e != nil {
			return err
		}
	}
	return nil
}

// link compiles the program's IR together with the runtime.
func (t *toolchain) link(ll string, objs []string, out string, extra []string) error {
	if t.sanitize != "" {
		return t.linkSanitized(ll, objs, out)
	}
	args := append(append(t.linkArgs(), extra...), ll)
	args = append(args, objs...)
	args = append(args, "-lm", "-o", out)
	if err := t.run(args...); err != nil {
		return err
	}
	if runtime.GOOS == "linux" {
		return addTrace(out, !t.debug)
	}
	return nil
}

func (t *toolchain) linkArgs() []string {
	args := append([]string{}, t.flags...)
	args = append(args, "-Wno-override-module")
	if t.lto() {
		args = append(args, "-flto=full")
		if t.lld {
			// The program has been through clang's pipeline once before it is
			// linked. LLVM's LTO pipeline unrolls loops before it looks for
			// straight-line code to vectorise, and then packs neighbouring
			// passes of loops that carry values from one pass to the next
			// (SHA-256 lost a quarter); the first time round it does so after.
			args = append(args, "-fuse-ld=lld", "-Wl,--lto-O"+fmt.Sprint(min(t.opt, 3)), "-Wl,-mllvm,-vectorize-slp=false")
		}
	}
	if runtime.GOOS == "linux" {
		args = append(args, "-no-pie")
	}
	return args
}

// linkSanitized compiles the program and links it with the sanitizer's runtime:
// clang's if it is installed, otherwise gcc's, which has the same interface.
func (t *toolchain) linkSanitized(ll string, objs []string, out string) error {
	obj := ll + ".o"
	if err := t.run(append(append([]string{}, t.flags...), "-Wno-override-module", "-c", ll, "-o", obj)...); err != nil {
		return err
	}
	args := append([]string{"-fsanitize=" + t.sanitize, "-pthread", "-no-pie", obj}, objs...)
	args = append(args, "-lm", "-o", out)
	err := t.run(args...)
	if err == nil {
		return nil
	}
	gcc, e := exec.LookPath("gcc")
	if e != nil {
		return err
	}
	if msg, e := exec.Command(gcc, args...).CombinedOutput(); e != nil {
		return fmt.Errorf("no sanitizer runtime: %w\ngcc: %s", err, msg)
	}
	return nil
}

// asm writes the assembly of the program without the runtime.
func (t *toolchain) asm(ll, out string) error {
	args := append([]string{}, t.flags...)
	return t.run(append(args, "-Wno-override-module", "-S", ll, "-o", out)...)
}

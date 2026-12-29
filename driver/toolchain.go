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
	"sync"
	"time"

	"github.com/anicoll/alloy"
	"github.com/anicoll/alloy/codegen"
	"github.com/anicoll/alloy/mod"
	"github.com/anicoll/alloy/target"
)

// toolchain is clang plus the flags every object is built with.
type toolchain struct {
	cc, version string
	os, arch    string // of the programs built, in Go's names
	opt         int
	debug       bool
	flags       []string // shared by the runtime, the program and the link
	lld         bool
	sanitize    string
	noLTO       bool
	cLibs       []string // C libraries to link, by name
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

type probeResult struct {
	tgt target.Target
	err error
}

var probeMu sync.Mutex
var probes = map[string]probeResult{}

// probeClangTarget is the lightweight clang probe for the frontend: it
// names the target ALLOYC_CC builds for, memoized by the compiler's
// resolved path, its size and when it last changed, so a rewritten
// wrapper script is probed again.
func probeClangTarget(o Options) (target.Target, error) {
	name := os.Getenv("ALLOYC_CC")
	if name == "" {
		name = "clang"
	}
	cc, err := exec.LookPath(name)
	key := name
	if err == nil {
		key = cc
		if fi, e := os.Stat(cc); e == nil {
			key = fmt.Sprintf("%s\x00%d\x00%d", cc, fi.ModTime().UnixNano(), fi.Size())
		}
	}
	probeMu.Lock()
	defer probeMu.Unlock()
	if r, ok := probes[key]; ok {
		return r.tgt, r.err
	}
	if err != nil {
		err = fmt.Errorf("C compiler %q not found: alloyc needs clang %d or later to build programs; install it (e.g. sudo apt-get install clang-%d lld-%d) or set ALLOYC_CC to a clang %d or later binary", name, minClangMajor, minClangMajor, minClangMajor, minClangMajor)
		probes[key] = probeResult{err: err}
		return target.Target{}, err
	}
	v, err := exec.Command(cc, "--version").Output()
	if err != nil {
		err = fmt.Errorf("%s --version: %w", cc, err)
		probes[key] = probeResult{err: err}
		return target.Target{}, err
	}
	goos, goarch := clangTarget(string(v))
	tgt := target.Target{OS: goos, Arch: goarch}
	probes[key] = probeResult{tgt: tgt}
	return tgt, nil
}

// ResolveTarget names the system an explicit target asks for, or, for
// "", the one ALLOYC_CC builds for, falling back to this machine's
// when the compiler can't be probed.
func ResolveTarget(explicit string) (target.Target, error) {
	if explicit != "" {
		return target.Parse(explicit, target.Host())
	}
	if probed, err := probeClangTarget(Options{}); err == nil {
		return probed, nil
	}
	return target.Host(), nil
}

// targetMismatch refuses an explicit -target the C compiler won't
// build for. clang is the target the compiler builds for.
func targetMismatch(o Options, explicit, clang target.Target) error {
	if o.Target == "" || explicit == clang {
		return nil
	}
	return fmt.Errorf("-target=%s, but clang builds for %s: name the system clang builds for in -target, or name that system's clang in ALLOYC_CC", o.Target, clang.String())
}

// checkBuildTarget refuses a -target that the C compiler won't build for.
func checkBuildTarget(o *Options, tc *toolchain) error {
	if o.Target == "" {
		return nil
	}
	parsed, err := target.Parse(o.Target, target.Host())
	if err != nil {
		return err
	}
	want := target.Target{OS: tc.os, Arch: tc.arch}
	return targetMismatch(*o, parsed, want)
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
	t.os, t.arch = clangTarget(t.version)
	switch t.os {
	case "linux":
		_, err = exec.LookPath("ld.lld")
		t.lld = err == nil
	case "darwin":
		// Apple's linker does LTO with the libLTO beside clang. ld64.lld is only
		// sure to read the bitcode of the clang it came with.
		beside := filepath.Join(filepath.Dir(cc), "ld64.lld")
		if real, err := filepath.EvalSymlinks(cc); err == nil && real != cc {
			beside = filepath.Join(filepath.Dir(real), "ld64.lld")
		}
		_, err = os.Stat(beside)
		t.lld = err == nil
	}
	t.flags = []string{fmt.Sprintf("-O%d", o.Opt), "-fno-pie", "-pthread", "-fomit-frame-pointer"}
	if t.os == "darwin" { // every program is position independent there
		t.flags = []string{t.flags[0], "-pthread", "-fomit-frame-pointer"}
	}
	cpuFlag := "-march="
	if t.arch == "arm64" {
		cpuFlag = "-mcpu="
	}
	if t.arch == "amd64" {
		// LLVM counts on fast gather instructions. Since the fixes for Downfall they
		// are slow on many Intel CPUs, and never were fast on AMD's: a loop with
		// one took twice as long as without vectors.
		t.flags = append(t.flags, "-mno-gather")
	}
	cross := t.os != runtime.GOOS || t.arch != runtime.GOARCH
	if o.CPU != "" && o.CPU != "baseline" && !(cross && o.CPU == "native") {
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

// clangTarget reads what clang builds for from the output of clang
// --version. It is another system than this one if ALLOYC_CC names a
// script that runs clang with a --target.
func clangTarget(version string) (goos, goarch string) {
	goos, goarch = runtime.GOOS, runtime.GOARCH
	m := reTarget.FindStringSubmatch(version)
	if m == nil {
		return goos, goarch
	}
	switch cpu, _, _ := strings.Cut(m[1], "-"); cpu {
	case "aarch64", "arm64":
		goarch = "arm64"
	case "x86_64":
		goarch = "amd64"
	}
	switch {
	case strings.Contains(m[1], "-linux"):
		goos = "linux"
	case strings.Contains(m[1], "-apple-"):
		goos = "darwin"
	}
	return goos, goarch
}

// tripleTarget reads the system a clang target triple builds for.
// ok is false when the triple names neither a known architecture
// nor a known operating system.
func tripleTarget(triple string) (target.Target, bool) {
	cpu, _, _ := strings.Cut(triple, "-")
	var arch string
	switch cpu {
	case "aarch64", "arm64":
		arch = "arm64"
	case "x86_64":
		arch = "amd64"
	default:
		return target.Target{}, false
	}
	var osName string
	switch {
	case strings.Contains(triple, "-linux"):
		osName = "linux"
	case strings.Contains(triple, "apple") || strings.Contains(triple, "darwin"):
		osName = "darwin"
	default:
		return target.Target{}, false
	}
	return target.Target{OS: osName, Arch: arch}, true
}

// lto reports whether the runtime is linked as bitcode so that it inlines.
// -O1 is for quick builds: it goes without, which halves the time. On macOS
// debug information stays in the object files, which LTO doesn't leave behind.
func (t *toolchain) lto() bool {
	return !t.noLTO && t.sanitize == "" && t.opt > 1 && (t.lld || t.os == "darwin") && !(t.debug && t.os == "darwin")
}

func (t *toolchain) run(args ...string) error {
	out, err := exec.Command(t.cc, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", t.cc, strings.Join(args, " "), err, out)
	}
	return nil
}

var (
	reTarget   = regexp.MustCompile(`(?m)^Target: (\S+)`)
	reLayout   = regexp.MustCompile(`(?m)^target datalayout = "(.*)"$`)
	reTriple   = regexp.MustCompile(`(?m)^target triple = "(.*)"$`)
	reCPU      = regexp.MustCompile(`"target-cpu"="([^"]*)"`)
	reFeatures = regexp.MustCompile(`"target-features"="([^"]*)"`)
)

func (t *toolchain) sources() (names []string, data map[string][]byte, err error) {
	data = map[string][]byte{}
	entries, err := fs.ReadDir(alloy.Runtime, "runtime")
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		switch path.Ext(e.Name()) {
		case ".c", ".h", ".S":
			if t.os != "darwin" && strings.HasSuffix(strings.TrimSuffix(e.Name(), path.Ext(e.Name())), "_darwin") {
				continue
			}
			b, err := fs.ReadFile(alloy.Runtime, "runtime/"+e.Name())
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
		fmt.Fprintln(h, cpuModel())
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
	if got, ok := tripleTarget(o.Triple); ok {
		if want := (target.Target{OS: t.os, Arch: t.arch}); got != want {
			return nil, o, fmt.Errorf("clang builds for %s (the compiler probe says %s), but its --version says %s: the ALLOYC_CC wrapper must pass --target consistently", got.String(), o.Triple, want.String())
		}
	}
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
	args = append(append(args, t.libs()...), "-o", out)
	if err := t.run(args...); err != nil {
		return t.missing(err)
	}
	if t.os == "linux" {
		return addTrace(out, !t.debug)
	}
	return nil
}

// missing puts what to do about a C library that wasn't found before the
// linker's error, which holds the whole command.
func (t *toolchain) missing(err error) error {
	for _, name := range t.cLibs {
		q := regexp.QuoteMeta(name)
		if regexp.MustCompile(`(find library|cannot find|not found for) -l` + q + `(\s|:|$)|library '` + q + `' not found`).MatchString(err.Error()) {
			return fmt.Errorf("the C library %s, which a link line of %s names, was not found. Install its development files, or name its directory in LIBRARY_PATH\n%w", name, mod.FileName, err)
		}
	}
	return err
}

// libs are the libraries a program needs. Before glibc 2.34 dlopen, for TLS, was
// in one of its own.
func (t *toolchain) libs() []string {
	var args []string
	for _, name := range t.cLibs {
		args = append(args, "-l"+name)
	}
	if t.os == "linux" {
		return append(args, "-lm", "-Wl,--as-needed", "-ldl")
	}
	return append(args, "-lm")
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
	switch t.os {
	case "linux":
		args = append(args, "-no-pie")
	case "darwin":
		args = append(args, "-Wl,-dead_strip")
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
	args := append([]string{"-fsanitize=" + t.sanitize, "-pthread"}, obj)
	if t.os == "linux" {
		args = append(args, "-no-pie")
	}
	args = append(args, objs...)
	args = append(append(args, t.libs()...), "-o", out)
	err := t.run(args...)
	if err == nil {
		return nil
	}
	gcc, e := exec.LookPath("gcc")
	if e != nil {
		return t.missing(err)
	}
	if msg, e := exec.Command(gcc, args...).CombinedOutput(); e != nil {
		return t.missing(fmt.Errorf("no sanitizer runtime: %w\ngcc: %s", err, msg))
	}
	return nil
}

// asm writes the assembly of the program without the runtime.
func (t *toolchain) asm(ll, out string) error {
	args := append([]string{}, t.flags...)
	return t.run(append(args, "-Wno-override-module", "-S", ll, "-o", out)...)
}

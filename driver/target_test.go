package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/anicoll/alloy/target"
)

func TestTarget(t *testing.T) {
	for _, c := range [][3]string{
		{"Ubuntu clang version 18.1.3\nTarget: x86_64-pc-linux-gnu\nThread model: posix\n", "linux", "amd64"},
		{"clang version 18.1.3\nTarget: aarch64-unknown-linux-gnu\n", "linux", "arm64"},
		{"Apple clang version 17.0.0\nTarget: arm64-apple-darwin24.5.0\n", "darwin", "arm64"},
		{"clang version 20.1.0\nTarget: x86_64-apple-macosx13.0.0\n", "darwin", "amd64"},
		{"some other compiler\n", runtime.GOOS, runtime.GOARCH},
	} {
		if goos, arch := clangTarget(c[0]); goos != c[1] || arch != c[2] {
			t.Errorf("%q: %s/%s, want %s/%s", c[0], goos, arch, c[1], c[2])
		}
	}
}

func TestTripleTarget(t *testing.T) {
	for _, c := range []struct {
		triple string
		want   target.Target
		ok     bool
	}{
		{"x86_64-pc-linux-gnu", target.Target{OS: "linux", Arch: "amd64"}, true},
		{"aarch64-unknown-linux-gnu", target.Target{OS: "linux", Arch: "arm64"}, true},
		{"arm64-apple-darwin24.5.0", target.Target{OS: "darwin", Arch: "arm64"}, true},
		{"x86_64-apple-macosx13.0.0", target.Target{OS: "darwin", Arch: "amd64"}, true},
		{"", target.Target{}, false},
		{"riscv64-unknown-linux-gnu", target.Target{}, false},
		{"x86_64-pc-windows-msvc", target.Target{}, false},
	} {
		got, ok := tripleTarget(c.triple)
		if ok != c.ok || got != c.want {
			t.Errorf("tripleTarget(%q) = %v, %v; want %v, %v", c.triple, got, ok, c.want, c.ok)
		}
	}
}

func TestTargetMismatch(t *testing.T) {
	linux := target.Target{OS: "linux", Arch: "amd64"}
	darwin := target.Target{OS: "darwin", Arch: "arm64"}
	if err := targetMismatch(Options{}, linux, darwin); err != nil {
		t.Errorf("no -target: %v", err)
	}
	o := Options{Target: "darwin/arm64"}
	if err := targetMismatch(o, darwin, darwin); err != nil {
		t.Errorf("matching: %v", err)
	}
	err := targetMismatch(o, darwin, linux)
	if err == nil || !strings.Contains(err.Error(), "darwin/arm64") || !strings.Contains(err.Error(), "linux/amd64") || !strings.Contains(err.Error(), "ALLOYC_CC") {
		t.Errorf("mismatch: %v", err)
	}
}

// wrapperScript writes an ALLOYC_CC wrapper printing version as its
// --version output and exec'ing the real clang otherwise.
func wrapperScript(t *testing.T, version string) string {
	t.Helper()
	real, err := exec.LookPath("clang")
	if err != nil {
		real = "clang"
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "cc")
	text := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  printf '%s' '" + version + "'\n  exit 0\nfi\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(script, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestProbeMemoRewrite(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "cc")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(script, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("#!/bin/sh\nprintf 'clang version 20\\nTarget: x86_64-pc-linux-gnu\\n'\n")
	t.Setenv("ALLOYC_CC", script)
	got, err := probeClangTarget(Options{})
	if err != nil || got != (target.Target{OS: "linux", Arch: "amd64"}) {
		t.Fatalf("first probe: %v, %v", got, err)
	}
	// A longer script: the memo key's size (and mtime) must miss.
	write("#!/bin/sh\n# rewritten wrapper\nprintf 'clang version 20\\nTarget: arm64-apple-darwin24.5.0\\n'\n")
	got, err = probeClangTarget(Options{})
	if err != nil || got != (target.Target{OS: "darwin", Arch: "arm64"}) {
		t.Fatalf("rewritten probe: %v, %v; want darwin/arm64", got, err)
	}
}

func TestResolveTarget(t *testing.T) {
	script := wrapperScript(t, "clang version 20\nTarget: arm64-apple-darwin24\n")
	t.Setenv("ALLOYC_CC", script)
	got, err := ResolveTarget("")
	if err != nil || got != (target.Target{OS: "darwin", Arch: "arm64"}) {
		t.Errorf("ResolveTarget(\"\") = %v, %v; want darwin/arm64", got, err)
	}
	got, err = ResolveTarget("linux/arm64")
	if err != nil || got != (target.Target{OS: "linux", Arch: "arm64"}) {
		t.Errorf("ResolveTarget(linux/arm64) = %v, %v", got, err)
	}
}

// A wrapper whose --version lies about where clang builds: the
// runtime probe's triple disagrees, and the build refuses.
func TestBuildLyingVersion(t *testing.T) {
	real, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	dir := t.TempDir()
	prog := filepath.Join(dir, "prog")
	if err := os.MkdirAll(prog, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prog, "main.alloy"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "cc")
	text := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  printf 'clang version 20 (" + dir + ")\\nTarget: arm64-apple-darwin24\\n'\n  exit 0\nfi\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(script, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALLOYC_CC", script)
	err = Build(Options{Input: prog})
	if err == nil || !strings.Contains(err.Error(), "builds for") {
		t.Fatalf("Build with a lying --version: %v, want a builds-for error", err)
	}
}

// The cores of one arm64 machine can differ, and the order of the lines too.
func TestCPULines(t *testing.T) {
	got := cpuLines("processor\t: 0\nFeatures\t: fp asimd\nCPU part\t: 0xd05\n\nprocessor\t: 1\nFeatures\t: fp asimd\nCPU part\t: 0xd0b\nCPU revision\t: 1\n")
	if want := "Features\t: fp asimd\nCPU part\t: 0xd05\nCPU part\t: 0xd0b\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

package driver

import (
	"runtime"
	"testing"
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

// The cores of one arm64 machine can differ, and the order of the lines too.
func TestCPULines(t *testing.T) {
	got := cpuLines("processor\t: 0\nFeatures\t: fp asimd\nCPU part\t: 0xd05\n\nprocessor\t: 1\nFeatures\t: fp asimd\nCPU part\t: 0xd0b\nCPU revision\t: 1\n")
	if want := "Features\t: fp asimd\nCPU part\t: 0xd05\nCPU part\t: 0xd0b\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

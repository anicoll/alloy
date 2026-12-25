package driver

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// cpuModel describes this machine's processors as far as -cpu native depends on
// them.
func cpuModel() string {
	if runtime.GOOS == "darwin" {
		// The second one is there on Intel only.
		out, _ := exec.Command("sysctl", "-n", "machdep.cpu.brand_string", "machdep.cpu.features").Output()
		return string(out)
	}
	text, _ := os.ReadFile("/proc/cpuinfo")
	return cpuLines(string(text))
}

// cpuLines picks the lines of /proc/cpuinfo that tell processors apart, each
// once: the cores of an arm64 machine can differ.
func cpuLines(cpuinfo string) string {
	var b strings.Builder
	seen := map[string]bool{}
	for _, l := range strings.Split(cpuinfo, "\n") {
		name, _, _ := strings.Cut(l, ":")
		switch strings.TrimSpace(name) {
		case "flags", "model name", "Features", "CPU implementer", "CPU variant", "CPU part":
			if !seen[l] {
				seen[l] = true
				b.WriteString(l + "\n")
			}
		}
	}
	return b.String()
}
